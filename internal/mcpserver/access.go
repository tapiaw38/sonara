// Package mcpserver exposes only the restricted storage reader and organizer.
package mcpserver

import "sonara/internal/convtools"

// Access contains only the restricted capabilities granted to the MCP process.
type Access = convtools.Access
