// Node authorship belongs to the saved commit. It is never accepted from the
// executable workflow or carried into workflow inputs, exports or replay.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/model"
)

type NodeStamp struct {
	Actor  string `json:"actor"`
	Name   string `json:"name,omitempty"`
	At     string `json:"at"`
	Source string `json:"source,omitempty"`
	Origin string `json:"origin,omitempty"`
}

type NodeAttribution struct {
	Created   NodeStamp  `json:"created"`
	Updated   *NodeStamp `json:"updated,omitempty"`
	FirstSeen bool       `json:"first_seen,omitempty"`
}

type NodeRecord struct {
	NodeAttribution
	Hash string `json:"hash"`
}
type NodeHistory map[string]NodeRecord

// Only the node's own configuration contributes to its fingerprint. Layout,
// sibling ordering, and changes to a nested step have independent histories.
func nextNodeHistory(
	previous NodeHistory,
	d model.Definition,
	stamp NodeStamp,
	legacy bool,
	renames map[string]string,
) NodeHistory {
	next := NodeHistory{}
	ambiguous := map[string]bool{}
	add := func(key string, config any) {
		if key == "" || ambiguous[key] {
			return
		}
		if _, exists := next[key]; exists {
			delete(next, key)
			ambiguous[key] = true
			return
		}
		raw, _ := json.Marshal(config) // the store already accepted this JSON definition
		sum := sha256.Sum256(raw)
		hash := hex.EncodeToString(sum[:])
		rec, found := previous[key]

		if !found {
			rec = NodeRecord{NodeAttribution: NodeAttribution{Created: stamp, FirstSeen: legacy}}
		} else if hash != rec.Hash {
			rec.Updated = &stamp
		}
		rec.Hash = hash
		next[key] = rec
	}
	var walk func([]model.Step)
	walk = func(steps []model.Step) {
		for _, s := range steps {
			walk(s.Then)
			walk(s.Else)
			s.Then, s.Else = nil, nil
			s.Branches = append([]model.Branch(nil), s.Branches...)
			for i, branch := range s.Branches {
				walk(branch.Steps)
				s.Branches[i].Steps = nil
			}
			if projectDefinitionID.MatchString(s.ID) {
				add(s.ID, s)
			}
		}
	}
	if d.Layout != nil {
		for _, note := range d.Layout.Notes {
			add("@note:"+note.ID, note)
		}
		for _, section := range d.Layout.Sections {
			add("@section:"+section.ID, section)
		}
	}
	add("@trigger", struct {
		Trigger model.Trigger
		Kind    string
		Input   map[string]any
	}{d.Trigger, d.Kind, d.InputSchema})
	walk(d.Steps)
	for _, h := range d.SignalHandlers {
		walk(h.Steps)
		h.Steps = nil
		if projectDefinitionID.MatchString(h.ID) {
			add("@handler:"+h.ID, h)
		}
	}
	// A saved ID edit carries lineage only for a one-to-one rename of a
	// removed key. Copying a node cannot claim its creator.
	uses := map[string]int{}
	for _, old := range renames {
		uses[old]++
	}
	for key, old := range renames {
		rec, ok := next[key]
		prior, wasPresent := previous[old]
		_, newExisted := previous[key]
		_, oldRemains := next[old]
		if ok && wasPresent && !newExisted && !oldRemains && !ambiguous[old] && uses[old] == 1 {
			rec.Created = prior.Created
			rec.FirstSeen = prior.FirstSeen
			rec.Updated = &stamp
			next[key] = rec
		}
	}
	return next
}

func commitNodes(prev NodeHistory, c DefinitionCommit, meta CommitMeta) NodeHistory {
	if meta.newDefinition {
		prev = nil
	}
	// A pre-history draft can exist without any recorded commits.
	firstSeen := prev == nil && !meta.newDefinition
	return nextNodeHistory(
		prev,
		*c.Body,
		NodeStamp{
			Actor:  c.Actor,
			Name:   meta.ActorName,
			At:     c.CreatedAt,
			Source: meta.Source,
			Origin: meta.Origin,
		},
		firstSeen,
		meta.Renames,
	)
}

func legacyNodes(prev NodeHistory, c DefinitionCommit) NodeHistory {
	if c.NodeHistory != nil {
		return c.NodeHistory
	}
	return nextNodeHistory(prev, *c.Body, NodeStamp{Actor: c.Actor, At: c.CreatedAt}, true, nil)
}

func (s *Store) NodeHistory(ctx context.Context, id string, version int) (NodeHistory, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fileNodeHistory(ctx, id, version)
}

func (s *Store) fileNodeHistory(ctx context.Context, id string, version int) (NodeHistory, error) {
	dir := s.commitDir(id)
	files, err := os.ReadDir(dir) // filenames are ordered by zero-padded commit sequence
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	end := -1
	begin := 0
	var nodes NodeHistory
	read := func(i int) (DefinitionCommit, error) {
		var c DefinitionCommit
		if err := ctx.Err(); err != nil {
			return c, err
		}
		err := s.readJSON(filepath.Join(dir, files[i].Name()), &c)
		return c, err
	}
	for i := len(files) - 1; i >= 0; i-- {
		if !strings.HasSuffix(files[i].Name(), ".json") {
			continue
		}
		c, err := read(i)
		if err != nil {
			return nil, err
		}
		if end < 0 {
			if version > 0 && (c.PublishedVersion == nil || *c.PublishedVersion != version) {
				continue
			}
			end = i
		}
		if c.NodeHistory != nil {
			nodes = c.NodeHistory
			begin = i + 1
			break
		}
	}
	for i := begin; i <= end; i++ {
		if !strings.HasSuffix(files[i].Name(), ".json") {
			continue
		}
		c, err := read(i)
		if err != nil {
			return nil, err
		}
		nodes = legacyNodes(nodes, c)
	}
	return nodes, nil
}
