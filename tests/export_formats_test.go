package tests

import (
	"bytes"
	"testing"

	"noduno/internal/api/export"
)

func TestPDFExportPreservesUnicode(t *testing.T) {
	pdf := export.PDF("Eszközök", []string{"Felhasználó"}, [][]string{{"Árvíztűrő tükörfúrógép"}})
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("export did not create a PDF")
	}
	for _, entry := range []string{"/Subtype /Type0", "/Encoding /Identity-H", "/ToUnicode"} {
		if !bytes.Contains(pdf, []byte(entry)) {
			t.Errorf("PDF is missing Unicode font entry %q", entry)
		}
	}
}
