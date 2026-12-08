package ui

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestDetectIndent_FollowsTheFileThenTheLanguage(t *testing.T) {
	goLang := editor.LanguageNamed("Go")
	py := editor.LanguageNamed("Python")
	js := editor.LanguageNamed("JSON")
	cases := []struct {
		name  string
		text  string
		lang  *editor.Language
		style editor.IndentStyle
		size  int
	}{
		{"go tabs", "func main() {\n\tprintln(1)\n}\n", goLang, editor.IndentTabs, 4},
		{"python spaces", "def main():\n    print(1)\n", py, editor.IndentSpaces, 4},
		{"json two", "{\n  \"a\": 1\n}\n", js, editor.IndentSpaces, 2},
		{"plain", "hello\n", nil, editor.IndentSpaces, 4},
	}
	for _, tc := range cases {
		style, size := detectIndent(tc.text, tc.lang)
		if style != tc.style || size != tc.size {
			t.Errorf("%s: got %d/%d, want %d/%d", tc.name, style, size, tc.style, tc.size)
		}
	}
}
