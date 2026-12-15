// Package hostlib is the host library: the machines the user added, their
// tags, and the operations the sidebar needs on them (add, edit, delete,
// search, filter, and group by tag, as a flat list, or by recent use).
//
// A Library is safe for concurrent use. It persists itself through a
// store.Saver (debounced, atomic) and keeps secrets out of its file: hosts
// only carry secret references, and deleting a host deletes its secrets.
package hostlib
