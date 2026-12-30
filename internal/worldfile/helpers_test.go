package worldfile

import (
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/core/corepb"
)

func anyNew(s *core.Schema, url string, value []byte) (proto.Message, error) {
	mt, err := s.Types().FindMessageByURL(url)
	if err != nil {
		return nil, err
	}
	m := dynamicpb.NewMessage(mt.Descriptor())
	return m, proto.UnmarshalOptions{Resolver: s.Types()}.Unmarshal(value, m)
}

// sameEntity compares two entities component by component, reading each
// Any, since the same message can encode to different bytes.
func sameEntity(s *core.Schema, a, b *corepb.Entity) bool {
	if a.GetId() != b.GetId() || len(a.GetComponent()) != len(b.GetComponent()) {
		return false
	}
	for i, ca := range a.GetComponent() {
		cb := b.GetComponent()[i]
		if ca.GetTypeUrl() != cb.GetTypeUrl() {
			return false
		}
		ma, err1 := anyNew(s, ca.GetTypeUrl(), ca.GetValue())
		mb, err2 := anyNew(s, cb.GetTypeUrl(), cb.GetValue())
		if err1 != nil || err2 != nil || !proto.Equal(ma, mb) {
			return false
		}
	}
	return true
}
