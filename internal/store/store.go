// Package store keeps games, reconnect identities and world copies in Firestore.
//
// Everything lives under one root document, deployments/{name}, so staging and production
// (or parallel tests) can share a project without seeing each other's games. The root
// document is also a lease: one server holds it from Open until Close, so a second server,
// such as a new container during a deploy, cannot load or overwrite the same games.
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hotel-bellweather/internal/game"
	"os"
	"slices"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ErrNotFound reports a missing identity or world copy.
var ErrNotFound = errors.New("not found")

// ErrLeaseLost reports that another server took over this deployment's games.
var ErrLeaseLost = errors.New("another server holds this deployment's lease")

// DefaultLeaseTTL is how long a lease lasts without renewal. A server that stops without
// closing its store (a crash or a killed VM) blocks the next server for at most this long.
// The holder renews every third of it: every minute costs about 1,440 reads and writes a
// day, well within Firestore's free tier.
const DefaultLeaseTTL = 3 * time.Minute

// errHeld reports a lease that another live server holds.
var errHeld = errors.New("in use by another server")

type Identity struct{ ID, Name, TokenHash, GameCode string }

type Config struct {
	Project    string // Google Cloud project; any name works with the emulator.
	Database   string // Firestore database ID; empty means "(default)".
	Deployment string // Root document name, such as "production" or "staging".
	// LeaseTTL defaults to DefaultLeaseTTL.
	LeaseTTL time.Duration
	// LeaseWait is how long Open waits for another server's lease to be released or to
	// expire. Zero fails at once. A deploy sets it above LeaseTTL, so a new server waits
	// out the old one, or the lease of one that crashed.
	LeaseWait time.Duration
}

type Store struct {
	client *firestore.Client
	root   *firestore.DocumentRef
	holder string
	ttl    time.Duration
	stop   context.CancelFunc // Stops lease renewal, cancelling any renewal in flight.
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	// links caches each identity's last written game code, so a save rewrites an
	// identity only when a player joins a game, not on every checkpoint.
	links map[string]string
	// lost is closed once another server holds the lease; every write fails after that.
	lost     chan struct{}
	lostOnce sync.Once
}

// txTimeout bounds each transaction, so a stalled call can't hold a game or shutdown forever.
const txTimeout = 30 * time.Second

type lease struct {
	Holder    string    `firestore:"holder"`
	ExpiresAt time.Time `firestore:"expiresAt"`
}
type identityDoc struct {
	Name      string `firestore:"name"`
	TokenHash string `firestore:"tokenHash"`
	GameCode  string `firestore:"gameCode"`
	CreatedAt int64  `firestore:"createdAt"` // Unix seconds.
}

func Open(ctx context.Context, config Config) (*Store, error) {
	if config.Deployment == "" {
		return nil, errors.New("store: a deployment name is required")
	}
	database := config.Database
	if database == "" {
		database = firestore.DefaultDatabaseID
	}
	client, err := firestore.NewClientWithDatabase(ctx, config.Project, database)
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	s := &Store{
		client: client,
		root:   client.Collection("deployments").Doc(config.Deployment),
		holder: host + "-" + random(),
		ttl:    config.LeaseTTL,
		done:   make(chan struct{}),
		links:  map[string]string{},
		lost:   make(chan struct{}),
	}
	if s.ttl <= 0 {
		s.ttl = DefaultLeaseTTL
	}
	deadline := time.Now().Add(config.LeaseWait)
	for {
		err = s.acquire(ctx)
		if !errors.Is(err, errHeld) || !time.Now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			err = errors.Join(err, ctx.Err())
		case <-time.After(time.Second):
			continue
		}
		break
	}
	if err != nil {
		client.Close()
		return nil, err
	}
	renewing, stop := context.WithCancel(context.Background())
	s.stop = stop
	go s.renew(renewing)
	return s, nil
}

func random() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func (s *Store) acquire(ctx context.Context) error {
	return s.client.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		current, err := s.readLease(tx)
		if err != nil {
			return err
		}
		if current.Holder != "" && current.Holder != s.holder && time.Now().Before(current.ExpiresAt) {
			return fmt.Errorf("deployment %q is %w (%s) until %s", s.root.ID, errHeld, current.Holder, current.ExpiresAt.Format(time.RFC3339))
		}
		return tx.Set(s.root, lease{Holder: s.holder, ExpiresAt: time.Now().Add(s.ttl)})
	})
}
func (s *Store) readLease(tx *firestore.Transaction) (lease, error) {
	var l lease
	snap, err := tx.Get(s.root)
	if status.Code(err) == codes.NotFound {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	return l, snap.DataTo(&l)
}

// fence runs a transaction that first checks this server still holds the lease, so a server
// that lost it (after a long network partition, say) can never overwrite the new owner's games.
func (s *Store) fence(ctx context.Context, f func(*firestore.Transaction) error) error {
	select {
	case <-s.lost:
		return ErrLeaseLost
	default:
	}
	ctx, cancel := context.WithTimeout(ctx, txTimeout)
	defer cancel()
	return s.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		current, err := s.readLease(tx)
		if err != nil {
			return err
		}
		if current.Holder != s.holder {
			s.lostOnce.Do(func() { close(s.lost) })
			return ErrLeaseLost
		}
		return f(tx)
	})
}

// Lost is closed once this server finds that another server holds its lease. Game saves
// fail from then on, so the server should stop rather than keep playing unsaved games.
func (s *Store) Lost() <-chan struct{} { return s.lost }

func (s *Store) renew(ctx context.Context) {
	defer close(s.done)
	ticker := time.NewTicker(s.ttl / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			err := s.fence(ctx, func(tx *firestore.Transaction) error {
				return tx.Update(s.root, []firestore.Update{{Path: "expiresAt", Value: time.Now().Add(s.ttl)}})
			})
			if errors.Is(err, ErrLeaseLost) {
				fmt.Fprintf(os.Stderr, "store: %v; game saves will fail until restart\n", err)
				return
			}
			if err != nil {
				// A transient failure; the lease has LeaseTTL to recover before it lapses.
				fmt.Fprintf(os.Stderr, "store: renewing lease: %v\n", err)
			}
		}
	}
}

// Close releases the lease so the next server can start at once.
func (s *Store) Close() error {
	var err error
	s.once.Do(func() {
		s.stop()
		<-s.done
		err = s.fence(context.Background(), func(tx *firestore.Transaction) error {
			return tx.Set(s.root, lease{})
		})
		if errors.Is(err, ErrLeaseLost) {
			err = nil // Nothing to release.
		}
		err = errors.Join(err, s.client.Close())
	})
	return err
}

func (s *Store) identities() *firestore.CollectionRef { return s.root.Collection("identities") }
func (s *Store) games() *firestore.CollectionRef      { return s.root.Collection("games") }
func (s *Store) worlds() *firestore.CollectionRef     { return s.root.Collection("worlds") }

func (s *Store) CreateIdentity(i Identity) error {
	_, err := s.identities().Doc(i.ID).Create(context.Background(), identityDoc{Name: i.Name, TokenHash: i.TokenHash, CreatedAt: time.Now().Unix()})
	return err
}

// Lookup finds an identity by its token hash, or returns ErrNotFound.
func (s *Store) Lookup(hash string) (Identity, error) {
	docs, err := s.identities().Where("tokenHash", "==", hash).Limit(1).Documents(context.Background()).GetAll()
	if err != nil {
		return Identity{}, err
	}
	if len(docs) == 0 {
		return Identity{}, ErrNotFound
	}
	var d identityDoc
	if err = docs[0].DataTo(&d); err != nil {
		return Identity{}, err
	}
	return Identity{ID: docs[0].Ref.ID, Name: d.Name, TokenHash: d.TokenHash, GameCode: d.GameCode}, nil
}

func (s *Store) Load() ([]*game.State, error) {
	docs, err := s.games().Documents(context.Background()).GetAll()
	if err != nil {
		return nil, err
	}
	states := []*game.State{}
	for _, doc := range docs {
		data, ok := doc.Data()["snapshot"].(string)
		if !ok {
			return nil, fmt.Errorf("game %s has no snapshot", doc.Ref.ID)
		}
		var state game.State
		if err = json.Unmarshal([]byte(data), &state); err != nil {
			return nil, err
		}
		states = append(states, &state)
	}
	return states, nil
}

// Save writes a game's snapshot and links its players' identities to it, in one transaction.
func (s *Store) Save(state *game.State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	s.mu.Lock()
	changed := []string{}
	for _, p := range state.Players {
		if s.links[p.ID] != state.Code {
			changed = append(changed, p.ID)
		}
	}
	s.mu.Unlock()
	err = s.fence(context.Background(), func(tx *firestore.Transaction) error {
		if err := tx.Set(s.games().Doc(state.Code), map[string]any{"snapshot": string(data)}); err != nil {
			return err
		}
		for _, id := range changed {
			if err := tx.Update(s.identities().Doc(id), []firestore.Update{{Path: "gameCode", Value: state.Code}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	for _, id := range changed {
		s.links[id] = state.Code
	}
	s.mu.Unlock()
	return nil
}

// Delete removes a game and unlinks its players' identities.
func (s *Store) Delete(code string) error {
	members, err := s.identities().Where("gameCode", "==", code).Documents(context.Background()).GetAll()
	if err != nil {
		return err
	}
	err = s.fence(context.Background(), func(tx *firestore.Transaction) error {
		for _, doc := range members {
			if err := tx.Update(doc.Ref, []firestore.Update{{Path: "gameCode", Value: ""}}); err != nil {
				return err
			}
		}
		return tx.Delete(s.games().Doc(code))
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	for _, doc := range members {
		delete(s.links, doc.Ref.ID)
	}
	s.mu.Unlock()
	return nil
}

// Prune deletes identities more than a day old that hold no seat, except protected ones.
func (s *Store) Prune(protectedIDs []string) error {
	ctx := context.Background()
	// Filter seats here rather than in the query, so Firestore needs no composite index.
	it := s.identities().Where("createdAt", "<", time.Now().Unix()-86400).Documents(ctx)
	defer it.Stop()
	var stale []*firestore.DocumentRef
	for {
		doc, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return err
		}
		if code, _ := doc.Data()["gameCode"].(string); code == "" && !slices.Contains(protectedIDs, doc.Ref.ID) {
			stale = append(stale, doc.Ref)
		}
	}
	return s.deleteAll(stale)
}

// SaveWorld archives world content under its fingerprint, keeping any existing copy.
func (s *Store) SaveWorld(fingerprint string, content []byte) error {
	_, err := s.worlds().Doc(fingerprint).Create(context.Background(), map[string]any{"content": content})
	if status.Code(err) == codes.AlreadyExists {
		return nil
	}
	return err
}

// LoadWorld returns archived content, or ErrNotFound when none was kept.
func (s *Store) LoadWorld(fingerprint string) ([]byte, error) {
	doc, err := s.worlds().Doc(fingerprint).Get(context.Background())
	if status.Code(err) == codes.NotFound {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	content, ok := doc.Data()["content"].([]byte)
	if !ok {
		return nil, fmt.Errorf("world %s has no content", fingerprint)
	}
	return content, nil
}

// PruneWorlds deletes archived content that no listed fingerprint still needs.
func (s *Store) PruneWorlds(keep []string) error {
	refs, err := s.worlds().DocumentRefs(context.Background()).GetAll()
	if err != nil {
		return err
	}
	var unused []*firestore.DocumentRef
	for _, ref := range refs {
		if !slices.Contains(keep, ref.ID) {
			unused = append(unused, ref)
		}
	}
	return s.deleteAll(unused)
}

// deleteAll deletes documents in fenced transactions, within Firestore's 500-write limit.
func (s *Store) deleteAll(refs []*firestore.DocumentRef) error {
	for chunk := range slices.Chunk(refs, 400) {
		err := s.fence(context.Background(), func(tx *firestore.Transaction) error {
			for _, ref := range chunk {
				if err := tx.Delete(ref); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
