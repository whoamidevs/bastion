package report

// PDF rendering: a printable A4 report for a client or a manager. Same rule
// as the rest of the package — only Findings, Score, Env, Server, History and
// Changes reach the page, never raw collector output.

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"

	"bastion/internal/security"
)

// ScorePoint is one past assessment for the "score over time" chart.
type ScorePoint struct {
	At    time.Time
	Total int
}

// ChangeLine is one change made on the server through Bastion.
type ChangeLine struct {
	At     time.Time
	Title  string
	Detail string
}

// maxChangeRows caps the "Что менялось" section.
const maxChangeRows = 30

// PDF renders the report as an A4 PDF document.
func PDF(r Report) (out []byte, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("report: pdf: %v", p)
		}
	}()
	// Two passes: the first one only counts pages so the footer can say
	// "стр. N из M" without placeholder tricks.
	first, err := renderPDF(r, 0)
	if err != nil {
		return nil, err
	}
	doc, err := renderPDF(r, first.PageNo())
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := doc.Output(&buf); err != nil {
		return nil, fmt.Errorf("report: pdf: %w", err)
	}
	return buf.Bytes(), nil
}

// SavePDF writes <dir>/<server>-<YYYYMMDD-HHMMSS>.pdf with 0600 permissions.
func SavePDF(dir string, r Report) (string, error) {
	if dir == "" {
		return "", errors.New("report: empty directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("report: mkdir: %w", err)
	}
	if r.GeneratedAt.IsZero() {
		r.GeneratedAt = time.Now()
	}
	path := filepath.Join(dir, fileStem(r)+".pdf")
	b, err := PDF(r)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return "", fmt.Errorf("report: write pdf: %w", err)
	}
	return path, nil
}

// --- palette (muted, prints well in colour and in greyscale) ---

type rgb struct{ r, g, b int }

var (
	cInk    = rgb{33, 37, 41}
	cText   = rgb{60, 66, 72}
	cMuted  = rgb{110, 117, 125}
	cFaint  = rgb{160, 167, 174}
	cRule   = rgb{222, 226, 230}
	cTrack  = rgb{236, 239, 242}
	cHead   = rgb{244, 246, 248}
	cAccent = rgb{36, 62, 99}
	cGreen  = rgb{58, 125, 84}
	cAmber  = rgb{184, 126, 40}
	cRed    = rgb{176, 64, 60}
	cGray   = rgb{130, 138, 146}
	cBlue   = rgb{86, 116, 148}
	cWhite  = rgb{255, 255, 255}
)

// tint mixes c with white; k=0 → c, k=1 → white.
func tint(c rgb, k float64) rgb {
	m := func(v int) int { return int(math.Round(float64(v) + (255-float64(v))*k)) }
	return rgb{m(c.r), m(c.g), m(c.b)}
}

func levelColor(v int) rgb {
	switch {
	case v >= 80:
		return cGreen
	case v >= 50:
		return cAmber
	}
	return cRed
}

func statusColor(s security.Status) rgb {
	switch s {
	case security.StatusPass:
		return cGreen
	case security.StatusFail:
		return cRed
	case security.StatusWarn:
		return cAmber
	case security.StatusInfo:
		return cBlue
	}
	return cGray
}

func severityColor(s security.Severity) rgb {
	switch s {
	case security.SevCritical, security.SevHigh:
		return cRed
	case security.SevMedium:
		return cAmber
	case security.SevLow:
		return cGray
	}
	return cBlue
}

// severityWord is the plain-language importance shown in the PDF.
func severityWord(s security.Severity) string {
	switch s {
	case security.SevCritical:
		return "критично"
	case security.SevHigh:
		return "высокая"
	case security.SevMedium:
		return "средняя"
	case security.SevLow:
		return "низкая"
	case security.SevInfo:
		return "справка"
	}
	return string(s)
}

// --- layout constants (mm) ---

const (
	pageW     = 210.0
	pageH     = 297.0
	marginX   = 18.0
	marginTop = 16.0
	bodyTop   = 22.0 // first content line on pages after the first
	bottomLim = 280.0
	contentW  = pageW - 2*marginX
)

const fontSans = "gosans"

type pdfDoc struct {
	*fpdf.Fpdf
	r     Report
	name  string
	loc   *time.Location
	total int // total pages (0 in the counting pass)
}

func renderPDF(r Report, totalPages int) (*pdfDoc, error) {
	f := fpdf.New("P", "mm", "A4", "")
	f.AddUTF8FontFromBytes(fontSans, "", goregular.TTF)
	f.AddUTF8FontFromBytes(fontSans, "B", gobold.TTF)
	f.SetMargins(marginX, marginTop, marginX)
	f.SetAutoPageBreak(true, pageH-bottomLim)
	f.SetCellMargin(0)
	f.SetCompression(true)
	f.SetCatalogSort(true)

	d := &pdfDoc{Fpdf: f, r: r, total: totalPages}
	d.name = r.Server.Name
	if d.name == "" {
		d.name = r.Server.Host
	}
	ts := r.GeneratedAt
	if ts.IsZero() {
		ts = time.Now()
		d.r.GeneratedAt = ts
	}
	d.loc = ts.Location()
	f.SetCreationDate(ts)
	f.SetModificationDate(ts)
	f.SetTitle(clean("Отчёт о безопасности сервера "+d.name), true)
	f.SetAuthor("Bastion Terminal", true)
	f.SetCreator(clean("Bastion Terminal "+r.BastionVersion), true)

	f.SetHeaderFunc(d.pageHeader)
	f.SetFooterFunc(d.pageFooter)
	f.AddPage()

	d.header()
	d.scoreCard()
	d.categories()
	d.history()
	d.priorities()
	d.findings()
	d.changes()
	d.playbooks()

	if err := f.Error(); err != nil {
		return nil, fmt.Errorf("report: pdf: %w", err)
	}
	return d, nil
}

// --- primitives ---

func (d *pdfDoc) font(style string, size float64, c rgb) {
	d.SetFont(fontSans, style, size)
	d.SetTextColor(c.r, c.g, c.b)
}

func (d *pdfDoc) fill(c rgb) { d.SetFillColor(c.r, c.g, c.b) }
func (d *pdfDoc) draw(c rgb) { d.SetDrawColor(c.r, c.g, c.b) }

// text writes one line at (x, y) where y is the top of a line of height h.
func (d *pdfDoc) text(x, y, w, h float64, align, s string) {
	d.SetXY(x, y)
	d.CellFormat(w, h, clean(s), "", 0, align, false, 0, "")
}

// wrap splits s into lines no wider than w with the current font.
func (d *pdfDoc) wrap(s string, w float64) []string {
	s = clean(s)
	if s == "" {
		return []string{""}
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		for _, l := range d.SplitText(para, w) {
			out = append(out, strings.TrimSpace(l))
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// para writes wrapped text at the current position and advances Y.
func (d *pdfDoc) para(x, w, lh float64, s string) {
	for _, l := range d.wrap(s, w) {
		if d.GetY()+lh > bottomLim {
			d.AddPage()
		}
		d.text(x, d.GetY(), w, lh, "L", l)
		d.SetY(d.GetY() + lh)
	}
}

// ensure starts a new page unless h millimetres still fit on this one.
func (d *pdfDoc) ensure(h float64) {
	if d.GetY()+h > bottomLim {
		d.AddPage()
	}
}

// section draws a section title with a small accent marker.
func (d *pdfDoc) section(title string, minBody float64) {
	d.ensure(14 + minBody)
	y := d.GetY() + 5
	if d.PageNo() > 1 && d.GetY() <= bodyTop+0.5 {
		y = d.GetY() // already at the top of a fresh page
	}
	d.fill(cAccent)
	d.Rect(marginX, y+1.2, 1.4, 4.6, "F")
	d.font("B", 12.5, cInk)
	d.text(marginX+4, y, contentW-4, 7, "L", title)
	d.SetY(y + 10)
}

func (d *pdfDoc) dateTime(t time.Time) string {
	return t.In(d.loc).Format("02.01.2006 15:04")
}

var monthsGen = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

func (d *pdfDoc) longDate(t time.Time) string {
	t = t.In(d.loc)
	zone, _ := t.Zone()
	return fmt.Sprintf("%d %s %d, %s (%s)", t.Day(), monthsGen[t.Month()-1], t.Year(), t.Format("15:04"), zone)
}

// --- page chrome ---

func (d *pdfDoc) pageHeader() {
	if d.PageNo() == 1 {
		d.fill(cAccent)
		d.Rect(0, 0, pageW, 3, "F")
		d.SetY(marginTop)
		return
	}
	d.font("", 8, cMuted)
	d.text(marginX, 9, contentW/2, 4, "L", "Отчёт о безопасности · "+d.name)
	d.text(marginX+contentW/2, 9, contentW/2, 4, "R", d.dateTime(d.r.GeneratedAt))
	d.draw(cRule)
	d.SetLineWidth(0.2)
	d.Line(marginX, 14.5, pageW-marginX, 14.5)
	d.SetY(bodyTop)
}

func (d *pdfDoc) pageFooter() {
	y := pageH - 12
	d.draw(cRule)
	d.SetLineWidth(0.2)
	d.Line(marginX, y-2, pageW-marginX, y-2)
	d.font("", 7.5, cMuted)
	left := "Bastion Terminal"
	if d.r.BastionVersion != "" {
		left += " " + d.r.BastionVersion
	}
	d.text(marginX, y, contentW/2, 4, "L", left)
	page := fmt.Sprintf("стр. %d", d.PageNo())
	if d.total > 0 {
		page += fmt.Sprintf(" из %d", d.total)
	}
	d.text(marginX+contentW/2, y, contentW/2, 4, "R", page)
}

// --- sections ---

func (d *pdfDoc) header() {
	r := d.r
	d.font("B", 8, cAccent)
	d.text(marginX, marginTop, contentW, 4, "L", "BASTION")
	d.font("B", 21, cInk)
	d.text(marginX, marginTop+5, contentW, 10, "L", "Отчёт о безопасности сервера")
	d.font("B", 13, cAccent)
	y := marginTop + 16
	for _, l := range d.wrap(d.name, contentW) {
		d.text(marginX, y, contentW, 6.5, "L", l)
		y += 6.5
	}
	y += 3

	addr := r.Server.Address()
	if r.Server.User != "" {
		addr = r.Server.User + "@" + addr
	}
	route := r.Route
	if route == "" || route == "direct" {
		route = "напрямую"
	}
	osName, kernel := "—", "—"
	if e := r.Env; e != nil {
		if e.PrettyName != "" {
			osName = e.PrettyName
		} else if s := strings.TrimSpace(e.Distro + " " + e.Version); s != "" {
			osName = s
		}
		if e.Kernel != "" {
			kernel = e.Kernel
			if e.Arch != "" {
				kernel += " (" + e.Arch + ")"
			}
		}
	}
	ver := r.BastionVersion
	if ver == "" {
		ver = "—"
	}
	cells := [][2]string{
		{"Адрес", addr},
		{"Дата отчёта", d.longDate(r.GeneratedAt)},
		{"Операционная система", osName},
		{"Ядро", kernel},
		{"Маршрут подключения", route},
		{"Версия Bastion Terminal", ver},
	}
	colW := contentW / 2
	for i := 0; i < len(cells); i += 2 {
		rowH := 0.0
		for j := 0; j < 2; j++ {
			d.font("", 9.5, cInk)
			n := len(d.wrap(cells[i+j][1], colW-6))
			if h := 4.2 + float64(n)*4.6; h > rowH {
				rowH = h
			}
		}
		for j := 0; j < 2; j++ {
			x := marginX + float64(j)*colW
			d.font("", 7.5, cMuted)
			d.text(x, y, colW-6, 4, "L", cells[i+j][0])
			d.font("", 9.5, cInk)
			ly := y + 4.2
			for _, l := range d.wrap(cells[i+j][1], colW-6) {
				d.text(x, ly, colW-6, 4.6, "L", l)
				ly += 4.6
			}
		}
		y += rowH + 2.2
	}
	d.draw(cRule)
	d.SetLineWidth(0.3)
	d.Line(marginX, y+1, pageW-marginX, y+1)
	d.SetY(y + 5)
}

func (d *pdfDoc) scoreCard() {
	s := d.r.Score
	lc := levelColor(s.Total)
	y := d.GetY()
	h := 36.0
	d.fill(tint(lc, 0.9))
	d.RoundedRect(marginX, y, contentW, h, 2.5, "1234", "F")
	d.fill(lc)
	d.Rect(marginX, y+5, 1.6, h-10, "F")

	// Big number + verdict.
	d.font("", 8, cMuted)
	d.text(marginX+8, y+5, 60, 4, "L", "Общая оценка")
	d.font("B", 40, lc)
	num := fmt.Sprintf("%d", s.Total)
	d.text(marginX+7, y+10, 40, 16, "L", num)
	nw := d.GetStringWidth(num)
	d.font("", 11, cMuted)
	d.text(marginX+8+nw+1.5, y+18.5, 20, 6, "L", "из 100")
	d.font("B", 11.5, lc)
	d.text(marginX+8, y+27, 60, 5, "L", s.Label())

	// Counters.
	stats := []struct {
		n     int
		label string
		c     rgb
	}{
		{s.Failed, "не в порядке", cRed},
		{s.Warned, "частично", cAmber},
		{s.Passed, "в порядке", cGreen},
		{s.Unknown, "не удалось\nпроверить", cGray},
	}
	x0 := marginX + 72
	cw := (contentW - 72 - 4) / float64(len(stats))
	for i, st := range stats {
		x := x0 + float64(i)*cw
		if i > 0 {
			d.draw(tint(lc, 0.65))
			d.SetLineWidth(0.2)
			d.Line(x-2, y+8, x-2, y+h-8)
		}
		d.fill(st.c)
		d.Circle(x+2, y+12.3, 1.3, "F")
		d.font("B", 18, cInk)
		d.text(x+5, y+8.5, cw-6, 8, "L", fmt.Sprintf("%d", st.n))
		d.font("", 8, cText)
		ly := y + 18
		for _, l := range strings.Split(st.label, "\n") {
			d.text(x+5, ly, cw-6, 3.8, "L", l)
			ly += 3.8
		}
	}
	d.SetY(y + h + 3)
	d.font("", 8, cMuted)
	d.para(marginX, contentW, 3.8, "Оценка от 0 до 100: чем выше, тем лучше защищён сервер. Каждая найденная проблема снижает оценку — тем сильнее, чем она серьёзнее. 80 и выше — хороший уровень.")
}

func (d *pdfDoc) categories() {
	var cats []security.Category
	for _, c := range categoriesOf(d.r) {
		if _, ok := d.r.Score.ByCategory[c]; ok || hasCategory(d.r.Findings, c) {
			cats = append(cats, c)
		}
	}
	if len(cats) == 0 {
		return
	}
	d.section("Оценка по разделам", 8)
	labelW, valW := 58.0, 14.0
	trackX := marginX + labelW
	trackW := contentW - labelW - valW - 4
	for _, c := range cats {
		d.ensure(8)
		y := d.GetY()
		d.font("", 9.5, cInk)
		d.text(marginX, y, labelW-3, 6, "L", fitText(d, c.Title(), labelW-3))
		d.fill(cTrack)
		d.RoundedRect(trackX, y+1.6, trackW, 2.8, 1.4, "1234", "F")
		v, ok := d.r.Score.ByCategory[c]
		if ok {
			lc := levelColor(v)
			if w := trackW * float64(clamp100(v)) / 100; w > 0.5 {
				d.fill(lc)
				d.RoundedRect(trackX, y+1.6, w, 2.8, math.Min(1.4, w/2), "1234", "F")
			}
			d.font("B", 9.5, lc)
			d.text(trackX+trackW+2, y, valW+2, 6, "R", fmt.Sprintf("%d", v))
		} else {
			d.font("", 9, cMuted)
			d.text(trackX+trackW+2, y, valW+2, 6, "R", "—")
		}
		d.SetY(y + 7.4)
	}
}

func hasCategory(fs []security.Finding, c security.Category) bool {
	for _, f := range fs {
		if f.Check.Category == c {
			return true
		}
	}
	return false
}

// chartPoints returns History plus the current assessment when the caller
// has not already put it there (last point older than a minute).
func (d *pdfDoc) chartPoints() []ScorePoint {
	pts := append([]ScorePoint(nil), d.r.History...)
	now := d.r.GeneratedAt
	if n := len(pts); n == 0 || pts[n-1].At.Before(now.Add(-time.Minute)) {
		pts = append(pts, ScorePoint{At: now, Total: d.r.Score.Total})
	}
	return pts
}

func (d *pdfDoc) history() {
	if len(d.r.History) < 2 {
		return
	}
	pts := d.chartPoints()
	chartH := 46.0
	d.section("Как менялась оценка", chartH+12)
	y0 := d.GetY() + 2
	axisW := 9.0
	x0 := marginX + axisW
	w := contentW - axisW - 4
	yOf := func(v int) float64 { return y0 + chartH - chartH*float64(clamp100(v))/100 }

	// Background bands by level, then grid.
	bands := []struct {
		lo, hi int
		c      rgb
	}{{80, 100, cGreen}, {50, 80, cAmber}, {0, 50, cRed}}
	for _, b := range bands {
		d.fill(tint(b.c, 0.93))
		d.Rect(x0, yOf(b.hi), w, yOf(b.lo)-yOf(b.hi), "F")
	}
	d.SetLineWidth(0.15)
	for v := 0; v <= 100; v += 25 {
		d.draw(tint(cRule, 0.2))
		d.Line(x0, yOf(v), x0+w, yOf(v))
		d.font("", 7, cMuted)
		d.text(marginX, yOf(v)-2, axisW-2, 4, "R", fmt.Sprintf("%d", v))
	}

	// X positions: proportional to time; evenly spaced if all at one moment.
	first, last := pts[0].At, pts[len(pts)-1].At
	span := last.Sub(first)
	pad := 4.0
	xs := make([]float64, len(pts))
	for i, p := range pts {
		if span > 0 {
			xs[i] = x0 + pad + (w-2*pad)*float64(p.At.Sub(first))/float64(span)
		} else {
			xs[i] = x0 + pad + (w-2*pad)*float64(i)/float64(len(pts)-1)
		}
	}

	d.draw(cAccent)
	d.SetLineWidth(0.6)
	d.SetLineCapStyle("round")
	d.SetLineJoinStyle("round")
	for i := 1; i < len(pts); i++ {
		d.Line(xs[i-1], yOf(pts[i-1].Total), xs[i], yOf(pts[i].Total))
	}
	d.SetLineWidth(0.4)
	labels := len(pts) <= 14
	prevLabelX := -100.0
	for i, p := range pts {
		x, y := xs[i], yOf(p.Total)
		if i == len(pts)-1 {
			d.fill(cAccent)
		} else {
			d.fill(cWhite)
		}
		d.Circle(x, y, 1.1, "FD")
		isLast := i == len(pts)-1
		if (labels && x-prevLabelX >= 7) || isLast {
			ly := y - 5.2
			if p.Total > 92 {
				ly = y + 1.4
			}
			st := ""
			if isLast {
				st = "B"
			}
			d.font(st, 7.5, cInk)
			d.text(x-6, ly, 12, 3.6, "C", fmt.Sprintf("%d", p.Total))
			prevLabelX = x
		}
	}

	// Date labels under the axis, skipping ones that would overlap.
	sameYear := first.In(d.loc).Year() == last.In(d.loc).Year()
	layout := "02.01"
	if !sameYear {
		layout = "02.01.06"
	}
	if span > 0 && span < 48*time.Hour {
		layout = "02.01 15:04"
	}
	d.font("", 7, cMuted)
	minGap := d.GetStringWidth(time.Time{}.Format(layout)) + 3
	lastX := math.Inf(-1)
	endX := xs[len(xs)-1]
	for i, p := range pts {
		x := xs[i]
		isLast := i == len(pts)-1
		if !isLast && (x-lastX < minGap || endX-x < minGap) {
			continue
		}
		d.text(x-12, y0+chartH+1.2, 24, 4, "C", p.At.In(d.loc).Format(layout))
		lastX = x
	}
	d.SetLineCapStyle("butt")
	d.SetLineJoinStyle("miter")
	d.SetY(y0 + chartH + 8)
}

func (d *pdfDoc) priorities() {
	top := security.Prioritized(d.r.Findings)
	d.section("Сделать в первую очередь", 14)
	if len(top) == 0 {
		d.font("", 10, cGreen)
		d.para(marginX, contentW, 5, "Серьёзных проблем не найдено.")
		return
	}
	d.font("", 8.5, cMuted)
	d.para(marginX, contentW, 4, "Самые важные проблемы — начните с них. Порядок учитывает, насколько каждая из них опасна.")
	d.SetY(d.GetY() + 2)
	textX := marginX + 10
	textW := contentW - 10
	for i, f := range top {
		how := f.Check.Explain.How
		if how == "" {
			how = f.Check.Advice
		}
		why := f.Check.Explain.Why
		d.font("B", 10.5, cInk)
		titleL := d.wrap(f.Check.Title, textW-30)
		d.font("", 9.2, cText)
		howL := d.wrap(how, textW)
		d.font("", 8.3, cMuted)
		var whyL []string
		if why != "" {
			whyL = d.wrap("Чем грозит: "+why, textW)
		}
		h := float64(len(titleL))*5.2 + float64(len(howL))*4.4 + float64(len(whyL))*3.9 + 4
		d.ensure(h)
		y := d.GetY()
		sc := severityColor(f.Check.Severity)
		d.fill(sc)
		d.Circle(marginX+3.4, y+2.7, 3.1, "F")
		d.font("B", 9, cWhite)
		d.text(marginX+0.3, y+0.7, 6.2, 4, "C", fmt.Sprintf("%d", i+1))

		d.font("B", 10.5, cInk)
		ly := y
		for _, l := range titleL {
			d.text(textX, ly, textW-30, 5.2, "L", l)
			ly += 5.2
		}
		d.font("", 7.5, sc)
		tag := severityWord(f.Check.Severity)
		if f.Status == security.StatusWarn {
			tag = "частично · " + tag
		}
		d.text(textX+textW-30, y+0.4, 30, 4.4, "R", tag)
		d.font("", 9.2, cText)
		for _, l := range howL {
			d.text(textX, ly, textW, 4.4, "L", l)
			ly += 4.4
		}
		d.font("", 8.3, cMuted)
		for _, l := range whyL {
			d.text(textX, ly, textW, 3.9, "L", l)
			ly += 3.9
		}
		d.SetY(ly + 4)
	}
}

// --- tables ---

type tcol struct {
	title string
	w     float64
}

type tcell struct {
	text  string
	style string
	size  float64
	color rgb
	mark  *rgb // draw a status dot instead of text
}

const (
	cellPadX = 1.8
	cellPadY = 1.7
)

func (d *pdfDoc) tableHeader(cols []tcol) {
	y := d.GetY()
	d.fill(cHead)
	d.Rect(marginX, y, contentW, 6.2, "F")
	d.font("B", 7.5, cMuted)
	x := marginX
	for _, c := range cols {
		d.text(x+cellPadX, y+1.1, c.w-2*cellPadX, 4, "L", c.title)
		x += c.w
	}
	d.SetY(y + 6.2)
}

func lineH(size float64) float64 { return size * 0.47 }

// rowLayout wraps every cell and returns the wrapped lines and row height.
func (d *pdfDoc) rowLayout(cols []tcol, cells []tcell) ([][]string, float64) {
	lines := make([][]string, len(cells))
	h := 0.0
	for i, c := range cells {
		if c.mark != nil {
			continue
		}
		d.SetFont(fontSans, c.style, c.size)
		lines[i] = d.wrap(c.text, cols[i].w-2*cellPadX)
		if ch := float64(len(lines[i])) * lineH(c.size); ch > h {
			h = ch
		}
	}
	return lines, h + 2*cellPadY
}

// table draws rows, keeping each row on one page and repeating the column
// header (and an optional caption) after every page break.
func (d *pdfDoc) table(cols []tcol, rows [][]tcell, caption func(cont bool)) {
	// A short table that does not fit here but fits on a page of its own
	// moves to the next page whole instead of being split into two stubs.
	total := 8 + 6.2
	for _, cells := range rows {
		_, h := d.rowLayout(cols, cells)
		total += h
	}
	if total <= 80 && d.GetY()+total > bottomLim {
		d.AddPage()
	}
	first := true
	for _, cells := range rows {
		lines, h := d.rowLayout(cols, cells)
		if first {
			d.ensure(8 + 6.2 + h)
			if caption != nil {
				caption(false)
			}
			d.tableHeader(cols)
			first = false
		} else if d.GetY()+h > bottomLim {
			d.AddPage()
			if caption != nil {
				caption(true)
			}
			d.tableHeader(cols)
		}
		y := d.GetY()
		x := marginX
		for i, c := range cells {
			if c.mark != nil {
				d.fill(*c.mark)
				d.Circle(x+c0(cols[i].w), y+cellPadY+lineH(9)/2, 1.25, "F")
				x += cols[i].w
				continue
			}
			d.font(c.style, c.size, c.color)
			ly := y + cellPadY
			lh := lineH(c.size)
			for _, l := range lines[i] {
				d.text(x+cellPadX, ly, cols[i].w-2*cellPadX, lh, "L", l)
				ly += lh
			}
			x += cols[i].w
		}
		d.draw(cRule)
		d.SetLineWidth(0.2)
		d.Line(marginX, y+h, marginX+contentW, y+h)
		d.SetY(y + h)
	}
}

func c0(w float64) float64 { return w / 2 }

func (d *pdfDoc) findings() {
	if len(d.r.Findings) == 0 {
		return
	}
	d.section("Результаты проверок", 30)
	groups := []struct {
		status security.Status
		title  string
	}{
		{security.StatusFail, "Не в порядке"},
		{security.StatusWarn, "Частично"},
		{security.StatusPass, "В порядке"},
		{security.StatusUnknown, "Не удалось проверить"},
		{security.StatusInfo, "Для справки"},
	}
	sorted := append([]security.Finding(nil), d.r.Findings...)
	security.SortFindings(sorted)
	cols := []tcol{{"", 6}, {"Важность", 21}, {"Проверка", 58}, {"Что обнаружено", contentW - 85}}
	for gi, g := range groups {
		var rows [][]tcell
		for _, f := range sorted {
			if f.Status != g.status {
				continue
			}
			mark := statusColor(f.Status)
			sevC := severityColor(f.Check.Severity)
			if f.Status != security.StatusFail && f.Status != security.StatusWarn {
				sevC = cMuted // importance matters only for open problems
			}
			ev := f.Evidence
			if f.Detail != "" {
				ev += " — " + f.Detail
			}
			if strings.TrimSpace(ev) == "" {
				ev = "—"
			}
			rows = append(rows, []tcell{
				{mark: &mark},
				{text: severityWord(f.Check.Severity), size: 8, color: sevC},
				{text: f.Check.Title, size: 8.8, color: cInk},
				{text: truncRunes(ev, 420), size: 8.2, color: cText},
			})
		}
		if len(rows) == 0 {
			continue
		}
		title, n, c := g.title, len(rows), statusColor(g.status)
		caption := func(cont bool) {
			y := d.GetY() + 2
			if (gi == 0 && !cont) || d.GetY() <= bodyTop+0.5 {
				y = d.GetY()
			}
			d.fill(c)
			d.Circle(marginX+1.6, y+3, 1.6, "F")
			d.font("B", 10.5, cInk)
			label := fmt.Sprintf("%s · %d", title, n)
			if cont {
				label += " (продолжение)"
			}
			d.text(marginX+5, y, contentW-5, 6, "L", label)
			d.SetY(y + 7.5)
		}
		d.table(cols, rows, caption)
		d.SetY(d.GetY() + 3)
	}
}

func (d *pdfDoc) changes() {
	if len(d.r.Changes) == 0 {
		return
	}
	d.section("Что менялось", 20)
	d.font("", 8.5, cMuted)
	d.para(marginX, contentW, 4, "Изменения на сервере, сделанные через Bastion Terminal, — сначала самые новые.")
	d.SetY(d.GetY() + 2)
	cols := []tcol{{"Когда", 28}, {"Что сделано", 62}, {"Подробности", contentW - 90}}
	list := d.r.Changes
	more := 0
	if len(list) > maxChangeRows {
		more = len(list) - maxChangeRows
		list = list[:maxChangeRows]
	}
	rows := make([][]tcell, 0, len(list))
	for _, ch := range list {
		when := "—"
		if !ch.At.IsZero() {
			when = d.dateTime(ch.At)
		}
		det := ch.Detail
		if strings.TrimSpace(det) == "" {
			det = "—"
		}
		rows = append(rows, []tcell{
			{text: when, size: 8.2, color: cText},
			{text: ch.Title, size: 8.8, color: cInk},
			{text: truncRunes(det, 300), size: 8.2, color: cText},
		})
	}
	d.table(cols, rows, nil)
	if more > 0 {
		d.SetY(d.GetY() + 2)
		d.font("", 8.5, cMuted)
		d.para(marginX, contentW, 4, fmt.Sprintf("…и ещё %d %s раньше.", more, plural(more, "изменение", "изменения", "изменений")))
	}
}

func (d *pdfDoc) playbooks() {
	if len(d.r.PlaybookVersions) == 0 {
		return
	}
	ids := sortedKeys(d.r.PlaybookVersions)
	d.ensure(12)
	d.SetY(d.GetY() + 6)
	d.font("", 7.5, cFaint)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, id+" "+d.r.PlaybookVersions[id])
	}
	d.para(marginX, contentW, 3.6, "Версии сценариев исправления: "+strings.Join(parts, ", ")+".")
}

// --- text helpers ---

// clean drops control characters and runes outside the Basic Multilingual
// Plane (the PDF font tables only cover the BMP).
func clean(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteRune(' ')
		case r == utf8.RuneError, r > 0xFFFF:
			b.WriteRune('?')
		case unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	rs := []rune(s)
	return strings.TrimSpace(string(rs[:n])) + "…"
}

// fitText shortens s with an ellipsis until it fits w with the current font.
func fitText(d *pdfDoc, s string, w float64) string {
	s = clean(s)
	if d.GetStringWidth(s) <= w {
		return s
	}
	rs := []rune(s)
	for len(rs) > 1 && d.GetStringWidth(string(rs)+"…") > w {
		rs = rs[:len(rs)-1]
	}
	return string(rs) + "…"
}

func clamp100(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func plural(n int, one, few, many string) string {
	n %= 100
	if n >= 11 && n <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
