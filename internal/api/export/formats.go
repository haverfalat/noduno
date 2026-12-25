package export

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"

	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func CSV(headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(headers)
	for _, r := range rows {
		_ = w.Write(r)
	}
	w.Flush()
	return buf.Bytes()
}

func JSONTable(headers []string, rows [][]string) []byte {
	out := make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		obj := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(r) {
				obj[h] = r[i]
			}
		}
		out = append(out, obj)
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return b
}

func JSONL(headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	for _, r := range rows {
		obj := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(r) {
				obj[h] = r[i]
			}
		}
		b, _ := json.Marshal(obj)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func TXT(headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	buf.WriteString(strings.Join(headers, "\t") + "\n")
	buf.WriteString(strings.Repeat("-", 80) + "\n")
	for _, r := range rows {
		buf.WriteString(strings.Join(r, "\t") + "\n")
	}
	return buf.Bytes()
}

func ZIPBundle(source string, headers []string, rows [][]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) {
		if f, err := zw.Create(name); err == nil {
			_, _ = f.Write(data)
		}
	}
	add(source+".csv", CSV(headers, rows))
	add(source+".json", JSONTable(headers, rows))
	add(source+".txt", TXT(headers, rows))
	_ = zw.Close()
	return buf.Bytes()
}

func XLSX(sheetName string, headers []string, rows [][]string) []byte {
	f := excelize.NewFile()
	defer f.Close()
	if sheetName == "" {
		sheetName = "Export"
	}
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheetName)

	writeRow := func(rowIdx int, cols []string) {
		vals := make([]any, len(cols))
		for i, v := range cols {
			vals[i] = v
		}
		cell, err := excelize.CoordinatesToCellName(1, rowIdx)
		if err == nil {
			_ = f.SetSheetRow(sheetName, cell, &vals)
		}
	}
	writeRow(1, headers)
	for i, r := range rows {
		writeRow(i+2, r)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil
	}
	return buf.Bytes()
}

func PDF(title string, headers []string, rows [][]string) []byte {
	pdf := fpdf.New("L", "mm", "A4", "")
	pdf.SetMargins(10, 12, 10)
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.AddPage()
	pdf.SetFont("Go", "B", 13)
	pdf.CellFormat(0, 8, title, "", 1, "L", false, 0, "")
	pdf.Ln(2)

	pageW, _ := pdf.GetPageSize()
	usableW := pageW - 20
	colCount := max(len(headers), 1)
	colW := usableW / float64(colCount)

	pdf.SetFont("Go", "B", 8)
	pdf.SetFillColor(235, 238, 242)
	for _, h := range headers {
		pdf.CellFormat(colW, 6, fitPDFCell(pdf, h, colW), "1", 0, "L", true, 0, "")
	}
	pdf.Ln(-1)

	pdf.SetFont("Go", "", 8)
	for _, r := range rows {
		for i := range headers {
			val := ""
			if i < len(r) {
				val = fitPDFCell(pdf, r[i], colW)
			}
			pdf.CellFormat(colW, 5.5, val, "1", 0, "L", false, 0, "")
		}
		pdf.Ln(-1)
	}

	var buf bytes.Buffer
	_ = pdf.Output(&buf)
	return buf.Bytes()
}

func fitPDFCell(pdf *fpdf.Fpdf, s string, width float64) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s)
	available := width - 2*pdf.GetCellMargin()
	if pdf.GetStringWidth(s) <= available {
		return s
	}
	const suffix = "..."
	available -= pdf.GetStringWidth(suffix)
	if available < 0 {
		return ""
	}
	end := 0
	for i := range s {
		if pdf.GetStringWidth(s[:i]) > available {
			break
		}
		end = i
	}
	return s[:end] + suffix
}
