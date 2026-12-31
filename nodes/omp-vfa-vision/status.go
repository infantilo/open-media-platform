package main

import (
	"sort"
	"sync"
	"time"
)

// camKey: Kamera-Kennungen sind nur je Automat eindeutig.
type camKey struct{ owner, id string }

// camState ist der Live-Zustand einer Kamera für die Oberfläche.
type camState struct {
	Owner string `json:"owner"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Faces []Face `json:"faces"`
	AgeMs int64  `json:"ageMs"`
	at    time.Time
}

type statusStore struct {
	mu   sync.Mutex
	cams map[camKey]*camState
}

var status = &statusStore{cams: map[camKey]*camState{}}

func (s *statusStore) add(id camKey, name, url string) {
	s.mu.Lock()
	s.cams[id] = &camState{Owner: id.owner, ID: id.id, Name: name, URL: url, Faces: []Face{}}
	s.mu.Unlock()
}

func (s *statusStore) rename(id camKey, name string) {
	s.mu.Lock()
	if c := s.cams[id]; c != nil {
		c.Name = name
	}
	s.mu.Unlock()
}

func (s *statusStore) remove(id camKey) {
	s.mu.Lock()
	delete(s.cams, id)
	s.mu.Unlock()
}

func (s *statusStore) report(id camKey, faces []Face, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.cams[id]
	if c == nil {
		return
	}
	c.at = time.Now()
	if err != nil {
		c.OK, c.Error = false, err.Error()
		return
	}
	if faces == nil {
		faces = []Face{}
	}
	c.OK, c.Error, c.Faces = true, "", faces
}

func (s *statusStore) snapshot() []camState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]camState, 0, len(s.cams))
	for _, c := range s.cams {
		v := *c
		if !v.at.IsZero() {
			v.AgeMs = time.Since(v.at).Milliseconds()
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Owner != out[j].Owner {
			return out[i].Owner < out[j].Owner
		}
		return out[i].ID < out[j].ID
	})
	return out
}
