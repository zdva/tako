package workspace

import (
	"runtime"
	"testing"
)

func TestNativeReportedDir(t *testing.T) {
	if got := nativeReportedDir("/tmp/a"); got != "/tmp/a" {
		t.Fatalf("posix path became %q", got)
	}
	if runtime.GOOS != "windows" {
		return
	}
	if got := nativeReportedDir("/C:/Users/me/my backups"); got != `C:\Users\me\my backups` {
		t.Fatalf("drive path became %q", got)
	}
}
