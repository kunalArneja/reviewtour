package pr

import "testing"

func TestDecodeFilePagesKeepsEveryPage(t *testing.T) {
	files, err := decodeFilePages([]byte(`[[{"filename":"a.go"},{"filename":"b.go"}],[{"filename":"c.go","status":"added"}]]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 || files[2].Path != "c.go" || files[2].Status != "added" {
		t.Fatalf("a page was lost: %+v", files)
	}
}
