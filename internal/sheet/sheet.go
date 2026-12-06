// Package sheet reads an Excel workbook (.xlsx, .xlsm) as text, for Spark to
// show: each sheet's cells as Excel shows them in the General format, dates as
// dates and percentages as percentages. Formulas show their last result, as
// saved; styles, merged cells, charts and pictures are not read.
//
// It reads the workbook's parts with the standard library alone (a workbook
// is a zip of XML), decoding each sheet as a stream, and stops at the limits
// it is given, so a large or hostile file costs no more than they allow.
package sheet

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
)

// Sheet is one sheet of a workbook.
type Sheet struct {
	Name   string     `json:"name"`
	Hidden bool       `json:"hidden,omitempty"`
	Rows   [][]string `json:"rows"`
	More   bool       `json:"more,omitempty"` // rows or columns past the limits were left out
}

// Limits are the most that is read.
type Limits struct {
	Rows   int // per sheet
	Cols   int // per row
	Sheets int
	Cells  int // in all the sheets together: a sheet past them is named, and not read
}

// What any one part may hold, uncompressed: a part over it is not read.
const (
	maxPart    = 64 << 20  // the workbook, its relations, the styles, the shared strings
	maxSheet   = 256 << 20 // one sheet, read as a stream
	maxStrings = 1 << 20   // shared strings
)

var errNotWorkbook = errors.New("this is not an Excel workbook that can be shown (.xlsx)")

// Read reads the workbook at path.
func Read(file string, limits Limits) ([]Sheet, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, errNotWorkbook
	}
	defer z.Close()
	return read(&z.Reader, limits)
}

type book struct {
	files    map[string]*zip.File
	strings  []string
	dates    map[int]dateKind // style index -> what its number format shows
	percent  map[int]bool
	date1904 bool
	cells    int // read so far, in all the sheets
}

func read(z *zip.Reader, limits Limits) ([]Sheet, error) {
	b := &book{files: map[string]*zip.File{}, dates: map[int]dateKind{}, percent: map[int]bool{}}
	for _, f := range z.File {
		b.files[strings.TrimPrefix(f.Name, "/")] = f
	}
	workbook := b.officeDocument()
	entries, err := b.sheets(workbook)
	if err != nil {
		return nil, err
	}
	if err := b.readStrings(path.Join(path.Dir(workbook), "sharedStrings.xml"), workbook); err != nil {
		return nil, err
	}
	b.readStyles(workbook)

	out := []Sheet{}
	for _, e := range entries {
		if limits.Sheets > 0 && len(out) >= limits.Sheets {
			break
		}
		s := Sheet{Name: e.name, Hidden: e.hidden, Rows: [][]string{}}
		if b.full(limits) {
			s.More = true
		} else if f := b.files[e.part]; f != nil {
			if err := b.readSheet(f, &s, limits); err != nil {
				return nil, fmt.Errorf("sheet %s: %w", e.name, err)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// open opens a part, refusing one larger than limit.
func (b *book) open(name string, limit int64) (io.ReadCloser, error) {
	f := b.files[name]
	if f == nil {
		return nil, nil
	}
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("%s is too large to show", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(r, limit), r}, nil
}

// officeDocument is where the workbook part is: what the package's relations
// name, or the usual place.
func (b *book) officeDocument() string {
	if rels := b.relations("_rels/.rels", ""); rels != nil {
		for _, r := range rels {
			if strings.HasSuffix(r.kind, "/officeDocument") && b.files[r.target] != nil {
				return r.target
			}
		}
	}
	return "xl/workbook.xml"
}

type relation struct{ id, target, kind string }

// relations reads a relations part; targets are made full paths, relative to
// the folder of the part they belong to (from).
func (b *book) relations(name, from string) []relation {
	r, err := b.open(name, maxPart)
	if err != nil || r == nil {
		return nil
	}
	defer r.Close()
	var out []relation
	d := xml.NewDecoder(r)
	for {
		tok, err := d.Token()
		if err != nil {
			return out
		}
		el, ok := tok.(xml.StartElement)
		if !ok || el.Name.Local != "Relationship" {
			continue
		}
		rel := relation{id: attr(el, "Id"), kind: attr(el, "Type")}
		target := attr(el, "Target")
		if strings.HasPrefix(target, "/") {
			rel.target = strings.TrimPrefix(target, "/")
		} else {
			rel.target = path.Join(path.Dir(from), target)
		}
		out = append(out, rel)
	}
}

type entry struct {
	name   string
	part   string
	hidden bool
}

// sheets lists the workbook's sheets in their order, with the part each is in.
func (b *book) sheets(workbook string) ([]entry, error) {
	r, err := b.open(workbook, maxPart)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errNotWorkbook
	}
	defer r.Close()
	rels := map[string]string{}
	for _, rel := range b.relations(path.Join(path.Dir(workbook), "_rels", path.Base(workbook)+".rels"), workbook) {
		rels[rel.id] = rel.target
	}
	var out []entry
	d := xml.NewDecoder(r)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errNotWorkbook
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch el.Name.Local {
		case "workbookPr":
			b.date1904 = truthy(attr(el, "date1904"))
		case "sheet":
			// The relation's id is r:id, in whichever namespace this OOXML flavour uses.
			id := ""
			for _, a := range el.Attr {
				if a.Name.Local == "id" && a.Name.Space != "" {
					id = a.Value
				}
			}
			state := attr(el, "state")
			out = append(out, entry{name: attr(el, "name"), part: rels[id], hidden: state == "hidden" || state == "veryHidden"})
		}
	}
	return out, nil
}

// readStrings reads the shared strings: rich text is its runs' text put
// together, without the phonetic guide some languages add.
func (b *book) readStrings(fallback, workbook string) error {
	name := fallback
	for _, rel := range b.relations(path.Join(path.Dir(workbook), "_rels", path.Base(workbook)+".rels"), workbook) {
		if strings.HasSuffix(rel.kind, "/sharedStrings") {
			name = rel.target
		}
	}
	r, err := b.open(name, maxPart)
	if err != nil || r == nil {
		return err
	}
	defer r.Close()
	d := xml.NewDecoder(r)
	var text strings.Builder
	inItem, inText, phonetic := false, false, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errors.New("its shared strings cannot be read")
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "si":
				inItem = true
				text.Reset()
			case "rPh":
				phonetic++
			case "t":
				inText = inItem && phonetic == 0
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "si":
				if len(b.strings) >= maxStrings {
					return errors.New("it holds too many strings to show")
				}
				b.strings = append(b.strings, text.String())
				inItem = false
			case "rPh":
				phonetic--
			case "t":
				inText = false
			}
		case xml.CharData:
			if inText {
				text.Write(el)
			}
		}
	}
}

type dateKind int

const (
	notDate dateKind = iota
	dateOnly
	timeOnly
	dateAndTime
)

// readStyles learns which cell styles show a number as a date, a time or a
// percentage. A workbook without styles shows every number as a number.
func (b *book) readStyles(workbook string) {
	name := path.Join(path.Dir(workbook), "styles.xml")
	for _, rel := range b.relations(path.Join(path.Dir(workbook), "_rels", path.Base(workbook)+".rels"), workbook) {
		if strings.HasSuffix(rel.kind, "/styles") {
			name = rel.target
		}
	}
	r, err := b.open(name, maxPart)
	if err != nil || r == nil {
		return
	}
	defer r.Close()
	custom := map[int]string{}
	d := xml.NewDecoder(r)
	inCellXfs, index := false, 0
	for {
		tok, err := d.Token()
		if err != nil {
			return
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "numFmt":
				if id, err := strconv.Atoi(attr(el, "numFmtId")); err == nil {
					custom[id] = attr(el, "formatCode")
				}
			case "cellXfs":
				inCellXfs, index = true, 0
			case "xf":
				if !inCellXfs {
					continue
				}
				id, _ := strconv.Atoi(attr(el, "numFmtId"))
				code, isCustom := custom[id]
				switch {
				case isCustom:
					if kind := dateOf(code); kind != notDate {
						b.dates[index] = kind
					} else if strings.Contains(stripLiterals(code), "%") {
						b.percent[index] = true
					}
				case id == 9 || id == 10:
					b.percent[index] = true
				default:
					if kind := builtinDate(id); kind != notDate {
						b.dates[index] = kind
					}
				}
				index++
			}
		case xml.EndElement:
			if el.Name.Local == "cellXfs" {
				inCellXfs = false
			}
		}
	}
}

// builtinDate is what Excel's own number formats show (ECMA-376, 18.8.30,
// with the East Asian ones Excel adds).
func builtinDate(id int) dateKind {
	switch {
	case id >= 14 && id <= 17, id >= 27 && id <= 31, id >= 34 && id <= 36, id >= 50 && id <= 58:
		return dateOnly
	case id >= 18 && id <= 21, id >= 45 && id <= 47, id == 32 || id == 33:
		return timeOnly
	case id == 22:
		return dateAndTime
	}
	return notDate
}

// stripLiterals takes out of a format code what it shows as it is: text in
// quotes, an escaped character, and what is in brackets (a colour, a locale).
func stripLiterals(code string) string {
	var out strings.Builder
	quoted, bracket := false, false
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case quoted:
			quoted = c != '"'
		case bracket:
			bracket = c != ']'
		case c == '"':
			quoted = true
		case c == '[':
			// [h], [mm] and [ss] are elapsed time, which is a time.
			if end := strings.IndexByte(code[i:], ']'); end > 0 && strings.Trim(strings.ToLower(code[i+1:i+end]), "hms") == "" {
				out.WriteString(code[i+1 : i+end])
				i += end
				continue
			}
			bracket = true
		case c == '\\' || c == '_' || c == '*':
			i++ // the next character is shown, padded or repeated as it is
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

// dateOf is what a custom number format shows.
func dateOf(code string) dateKind {
	// Only the first section, the one for positive numbers.
	code = strings.ToLower(stripLiterals(strings.SplitN(code, ";", 2)[0]))
	hasDate := strings.ContainsAny(code, "yd")
	hasTime := strings.ContainsAny(code, "hs") || strings.Contains(code, "am/pm")
	switch {
	case hasDate && hasTime:
		return dateAndTime
	case hasDate:
		return dateOnly
	case hasTime:
		return timeOnly
	}
	return notDate
}

// full says whether the workbook's cells have all been read that are to be.
func (b *book) full(limits Limits) bool { return limits.Cells > 0 && b.cells >= limits.Cells }

// readSheet reads one sheet's cells, up to the limits.
func (b *book) readSheet(f *zip.File, s *Sheet, limits Limits) error {
	if f.UncompressedSize64 > maxSheet {
		return errors.New("it is too large to show")
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	d := xml.NewDecoder(io.LimitReader(rc, maxSheet))

	rowAt, colAt := -1, -1
	var cell struct {
		kind, value, inline string
		style               int
		inValue, inInline   bool
	}
	var row []string
	put := func(col int, text string) {
		if col < 0 || text == "" {
			return
		}
		if limits.Cols > 0 && col >= limits.Cols {
			s.More = true
			return
		}
		for len(row) <= col {
			row = append(row, "")
		}
		row[col] = text
	}
	endRow := func() {
		if rowAt < 0 {
			return
		}
		for len(s.Rows) < rowAt {
			s.Rows = append(s.Rows, []string{})
		}
		s.Rows = append(s.Rows, row)
		b.cells += len(row)
		row = nil
	}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("it cannot be read")
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "row":
				next := rowAt + 1
				if n, err := strconv.Atoi(attr(el, "r")); err == nil && n-1 > rowAt {
					next = n - 1
				}
				if limits.Rows > 0 && next >= limits.Rows || b.full(limits) {
					s.More = true
					trimRows(s)
					return nil
				}
				rowAt, colAt, row = next, -1, nil
			case "c":
				colAt++
				if col, ok := column(attr(el, "r")); ok {
					colAt = col
				}
				cell.kind, cell.value, cell.inline = attr(el, "t"), "", ""
				cell.style, _ = strconv.Atoi(attr(el, "s"))
			case "v":
				cell.inValue = true
			case "is":
				cell.inInline = true
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "v":
				cell.inValue = false
			case "is":
				cell.inInline = false
			case "c":
				put(colAt, b.show(cell.kind, cell.value, cell.inline, cell.style))
			case "row":
				endRow()
			}
		case xml.CharData:
			switch {
			case cell.inValue:
				cell.value += string(el)
			case cell.inInline:
				cell.inline += string(el)
			}
		}
	}
	trimRows(s)
	return nil
}

// trimRows drops empty rows at the end.
func trimRows(s *Sheet) {
	for len(s.Rows) > 0 && len(s.Rows[len(s.Rows)-1]) == 0 {
		s.Rows = s.Rows[:len(s.Rows)-1]
	}
}

// show is a cell's value as Excel shows it.
func (b *book) show(kind, value, inline string, style int) string {
	switch kind {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || i < 0 || i >= len(b.strings) {
			return ""
		}
		return b.strings[i]
	case "inlineStr":
		return inline
	case "str", "e", "d":
		return value
	case "b":
		if strings.TrimSpace(value) == "1" {
			return "TRUE"
		}
		return "FALSE"
	}
	value = strings.TrimSpace(value)
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return value
	}
	if kind := b.dates[style]; kind != notDate {
		if t, ok := b.serial(n); ok {
			switch kind {
			case dateOnly:
				return t.Format("2006-01-02")
			case timeOnly:
				return t.Format("15:04:05")
			default:
				if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 {
					return t.Format("2006-01-02 15:04")
				}
				return t.Format("2006-01-02 15:04:05")
			}
		}
	}
	if b.percent[style] {
		return number(n*100) + "%"
	}
	return number(n)
}

// serial is the time a date serial number stands for.
func (b *book) serial(n float64) (time.Time, bool) {
	if n < 0 || n > 2958465 { // up to 9999-12-31
		return time.Time{}, false
	}
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC) // so 1900-03-01 on are right, as Excel counts
	if b.date1904 {
		base = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	ms := math.Round(n * 24 * 60 * 60 * 1000)
	return base.Add(time.Duration(ms) * time.Millisecond), true
}

// number is a number as Excel's General format shows it: at most 15
// significant digits, without an exponent for an everyday size.
func number(n float64) string {
	if n == 0 {
		return "0"
	}
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64)
	if a := math.Abs(rounded); a >= 1e-9 && a < 1e15 {
		return strconv.FormatFloat(rounded, 'f', -1, 64)
	}
	return strconv.FormatFloat(rounded, 'g', 15, 64)
}

// column is the index of a cell's column from its reference (C7 is 2).
func column(ref string) (int, bool) {
	col, letters := 0, 0
	for _, c := range ref {
		if c >= 'A' && c <= 'Z' {
			col = col*26 + int(c-'A'+1)
		} else if c >= 'a' && c <= 'z' {
			col = col*26 + int(c-'a'+1)
		} else {
			break
		}
		letters++
		if letters > 3 {
			return 0, false
		}
	}
	return col - 1, letters > 0
}

func attr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name && a.Name.Space == "" {
			return a.Value
		}
	}
	return ""
}

func truthy(v string) bool { return v == "1" || v == "true" }
