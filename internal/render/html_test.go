package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kunalarneja/reviewtour/internal/model"
)

func TestRowsNumberTheNewFileAndExposeHiddenCharacters(t *testing.T) {
	got := rows("@@ -10,3 +20,3 @@ func f() {\n ctx\n-old\n+new \u202ex\n@@ -40 +50 @@\n+y\n\\ No newline at end of file")
	want := []row{
		{Class: "hunk", Text: "func f() {"}, {New: 20, Sign: " ", Text: "ctx"}, {Class: "del", Sign: "-", Text: "old"},
		{Class: "add", New: 21, Sign: "+", Text: "new ⟨U+202E⟩x"}, {Class: "hunk"}, {Class: "add", New: 50, Sign: "+", Text: "y"},
		{Class: "hunk", Text: "\\ No newline at end of file"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d: got %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestSavedNotesCannotBreakOutOfTheScript(t *testing.T) {
	b, err := Served(&model.Tour{HeadSHA: "0123456789"}, App{Saved: json.RawMessage(`{"state":{"lines":{"a:1":"</script><script>alert(1)</script>"}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "<script>alert(1)") {
		t.Fatal("a note must stay data")
	}
}
