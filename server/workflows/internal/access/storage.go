package access

import "strings"

const PlatformStoragePrefix = "platform-"

// ResolveStorage is the only runtime lookup for File operations. Scope and
// privileges come from persisted records, never from a workflow or a client.
func (s State) ResolveStorage(team, id string) (StoredStorageConnection, bool) {
	c, ok := s.StorageConnections[team+"/"+id]
	if !ok && strings.HasPrefix(id, PlatformStoragePrefix) {
		c, ok = s.StorageConnections["/"+id]
	}
	if !ok || c.Disabled || team == "" || c.Connection.ID != id {
		return StoredStorageConnection{}, false
	}
	if c.PlatformManaged {
		global := c.TeamID == ""
		if !global && c.TeamID != team {
			return StoredStorageConnection{}, false
		}
		c.Connection, ok = c.Connection.ForManagedTeam(team, global, c.ExistingFiles)
		c.TeamID = team
	}
	return c, ok && c.TeamID == team
}
