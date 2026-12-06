package ui

import (
	"path/filepath"
	"testing"

	"github.com/zdva/tako/internal/model"
	"github.com/zdva/tako/internal/transfer"
)

func TestListingShowsDestinationOrNewChildOfParent(t *testing.T) {
	t.Parallel()
	const host model.ID = "web"
	local := t.TempDir()
	kept := []transfer.Entry{{Name: "incoming", Dir: true}, {Name: "notes.txt"}}
	cases := []struct {
		name    string
		remote  bool
		host    model.ID
		dir     string
		entries []transfer.Entry
		dst     transfer.Location
		want    bool
	}{
		{
			name: "local folder that is the destination",
			dir:  local, dst: transfer.Location{Path: local}, want: true,
		},
		{
			name: "trailing slash and dot segments still match",
			dir:  local + string(filepath.Separator),
			dst:  transfer.Location{Path: filepath.Join(local, "incoming", "..")},
			want: true,
		},
		{
			name: "parent of a destination folder that is not listed yet",
			dir:  local, entries: kept,
			dst:  transfer.Location{Path: filepath.Join(local, "fresh")},
			want: true,
		},
		{
			name: "parent that already lists the destination folder",
			dir:  local, entries: kept,
			dst:  transfer.Location{Path: filepath.Join(local, "incoming")},
			want: false,
		},
		{
			name: "some other local folder",
			dir:  filepath.Join(local, "elsewhere"),
			dst:  transfer.Location{Path: filepath.Join(local, "fresh")},
			want: false,
		},
		{
			name:   "remote folder that is the destination",
			remote: true, host: host, dir: "/var/data",
			dst:  transfer.Location{Host: host, Path: "/var/data/"},
			want: true,
		},
		{
			name:   "remote parent of a new folder",
			remote: true, host: host, dir: "/var",
			dst:  transfer.Location{Host: host, Path: "/var/fresh"},
			want: true,
		},
		{
			name:   "remote parent that already lists the folder",
			remote: true, host: host, dir: "/var",
			entries: []transfer.Entry{{Name: "data", Dir: true}},
			dst:     transfer.Location{Host: host, Path: "/var/data"},
			want:    false,
		},
		{
			name:   "a different host",
			remote: true, host: host, dir: "/var/data",
			dst:  transfer.Location{Host: "other", Path: "/var/data"},
			want: false,
		},
		{
			name: "local listing is not a remote destination",
			dir:  local, dst: transfer.Location{Host: host, Path: local},
			want: false,
		},
		{
			name:   "remote listing is not a local destination",
			remote: true, host: host, dir: "/var/data",
			dst:  transfer.Location{Path: "/var/data"},
			want: false,
		},
		{
			name: "empty listing path",
			dir:  "", dst: transfer.Location{Path: local},
			want: false,
		},
		{
			name: "empty destination",
			dir:  local, dst: transfer.Location{},
			want: false,
		},
		{
			name:   "remote root is the destination and not its own parent",
			remote: true, host: host, dir: "/",
			dst:  transfer.Location{Host: host, Path: "/"},
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := listingShows(tc.remote, tc.host, tc.dir, tc.entries, tc.dst)
			if got != tc.want {
				t.Fatalf("listingShows = %v, want %v", got, tc.want)
			}
		})
	}
}
