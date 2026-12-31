package mountio

import "context"

type waitingKey struct{}

// Waiting marks calls that a person is waiting for, such as opening a book.
func Waiting(ctx context.Context) context.Context {
	return context.WithValue(ctx, waitingKey{}, true)
}

// Door returns the door shared by sources on this storage.
func (g *Gate) Door() *Door {
	return g.door
}
