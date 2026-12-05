// Package files reads and writes UTF-8 text through a transfer endpoint.
//
// The file manager's editor uses it. Uploads and downloads stay on the
// transfer queue; this package never copies through a ".tako-part" file.
// Paths are joined with the endpoint's own [transport.FS.Join], so a
// remote Windows path is not rewritten with the local separator.
package files
