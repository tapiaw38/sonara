// Package mcpserver exposes only the restricted storage reader and organizer.
package mcpserver

import "sonara/internal/storage"

// Access contains the capabilities granted to the MCP process. The underlying
// Store stays private to storage; this package cannot mutate conversation data.
type Access struct {
	Reader    storage.Reader
	Organizer storage.Organizer
	Err       error // OpenExisting failure, returned by every tool without creating a database.
}
