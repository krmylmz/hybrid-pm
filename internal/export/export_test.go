package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestCSV(t *testing.T) {
	var b bytes.Buffer
	s := "x"
	if err := WriteCSV(&b, Table{Header: []string{"a", "b", "c"}, Rows: [][]any{{"=1+1", 2.5, &s}, {"ç, \"q\"", nil, -3}}}); err != nil {
		t.Fatal(err)
	}
	want := "\uFEFFa,b,c\n'=1+1,2.5,x\n\"ç, \"\"q\"\"\",,-3\n"
	if b.String() != want {
		t.Fatalf("got %q", b.String())
	}
}

func TestColName(t *testing.T) {
	for i, w := range map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB", 701: "ZZ", 702: "AAA"} {
		if colName(i) != w {
			t.Errorf("%d: %s", i, colName(i))
		}
	}
}

func TestXLSX(t *testing.T) {
	var b bytes.Buffer
	if err := WriteXLSX(&b, Table{Sheet: "Efor: raporu", Header: []string{"Kişi", "Saat"}, Rows: [][]any{{"Ayşe <&>", 7.5}, {"\x01Bob", 2}}}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		files[f.Name] = string(data)
		// Every part must be well-formed XML.
		d := xml.NewDecoder(bytes.NewReader(data))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
	}
	sheet := files["xl/worksheets/sheet1.xml"]
	for _, s := range []string{`<c r="A1" t="inlineStr" s="1">`, `Ayşe &lt;&amp;&gt;`, `<c r="B2"><v>7.5</v></c>`, `<c r="B3"><v>2</v></c>`, `>Bob<`} {
		if !strings.Contains(sheet, s) {
			t.Errorf("sheet lacks %s:\n%s", s, sheet)
		}
	}
	if !strings.Contains(files["xl/workbook.xml"], `name="Efor  raporu"`) {
		t.Errorf("sheet name: %s", files["xl/workbook.xml"])
	}
}
