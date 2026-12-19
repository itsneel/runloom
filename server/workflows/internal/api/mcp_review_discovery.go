package api

import (
	"errors"
	"sort"

	"github.com/itsneel/runloom/workflows/internal/access"
)

func (c mcpCall) reviewGroups() ([]string, error) {
	state, _, err := c.g.Directory.Repo.Module("identity").ReadOwned(c.ctx)
	if err != nil {
		return nil, errors.New("review groups unavailable")
	}
	team, ok := state.Orgs[c.id.Org].Teams[c.id.Team]
	if !ok {
		return nil, access.ErrForbidden
	}
	groups := []string{}
	seen := map[string]bool{}
	for id, group := range team.ReviewGroups {
		seen[id] = true
		if !group.Archived {
			groups = append(groups, id)
		}
	}
	for _, member := range team.Reviewers {
		for _, group := range member.Groups() {
			if !seen[group] {
				seen[group] = true
				groups = append(groups, group)
			}
		}
	}
	sort.Strings(groups)
	return groups, nil
}

type mcpStorageItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Writable bool   `json:"writable"`
}

type mcpStorageList struct {
	Items     []mcpStorageItem `json:"items"`
	DefaultID string           `json:"default_id,omitempty"`
}

func (c mcpCall) storageConnections() (mcpStorageList, error) {
	state, _, err := c.g.Directory.Repo.Module("secrets").ReadOwned(c.ctx)
	if err != nil {
		return mcpStorageList{}, errors.New("storage connections unavailable")
	}
	items, defaultID, _ := teamStorageList(state, c.id.Team)
	result := mcpStorageList{Items: make([]mcpStorageItem, 0, len(items)), DefaultID: defaultID}
	for _, item := range items {
		result.Items = append(result.Items, mcpStorageItem{ID: item.ID, Name: item.Name, Provider: item.Provider, Writable: item.Writable})
	}
	return result, nil
}
