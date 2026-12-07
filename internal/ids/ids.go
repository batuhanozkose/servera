// Package ids generates time-ordered UUIDv7 identifiers.
package ids

import "github.com/google/uuid"

// New returns a new UUIDv7. It panics only if the system random source fails.
func New() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}
