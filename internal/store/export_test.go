package store

import (
	"context"
	"time"
)

// StopRenewing simulates a crash: the lease is neither renewed nor released.
func (s *Store) StopRenewing() {
	close(s.stop)
	<-s.done
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	close(s.done)
}

// CreateIdentityAt creates an identity with a given creation time.
func (s *Store) CreateIdentityAt(i Identity, created time.Time) error {
	_, err := s.identities().Doc(i.ID).Create(context.Background(), identityDoc{Name: i.Name, TokenHash: i.TokenHash, CreatedAt: created.Unix()})
	return err
}
