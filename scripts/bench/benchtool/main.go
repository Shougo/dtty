// Command benchtool makes the input files for scripts/bench/run.sh and
// sums up its results. It is plain Go, with no cgo, so it builds without
// libghostty-vt or SDL.
//
//	go run ./scripts/bench/benchtool gen -dir DIR [-mib N]
//	go run ./scripts/bench/benchtool summary DIR
//	go run ./scripts/bench/benchtool latency FILE
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "gen":
		fs := flag.NewFlagSet("gen", flag.ExitOnError)
		dir := fs.String("dir", ".", "directory for the files")
		mib := fs.Int("mib", 32, "size of each file in MiB")
		fs.Parse(os.Args[2:])
		err = genAll(*dir, *mib<<20)
	case "summary":
		if len(os.Args) != 3 {
			usage()
		}
		err = summary(os.Stdout, os.Args[2])
	case "latency":
		if len(os.Args) != 3 {
			usage()
		}
		err = latency(os.Stdout, os.Args[2])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "benchtool:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: benchtool gen -dir DIR [-mib N] | benchtool summary DIR | benchtool latency FILE")
	os.Exit(2)
}

// A generator writes one kind of output until w has size bytes.
type generator struct {
	name string
	what string
	gen  func(w *bufio.Writer, r *rand.Rand, size int)
}

// generators are the kinds of output measured. Each stresses another
// part of a terminal: plain scrolling, attribute changes, wide
// characters, long wrapped lines and full-screen redraws without
// scrolling (as a TUI does).
var generators = []generator{
	{"ascii", "lines of printable ASCII (scrolling)", genASCII},
	{"sgr", "short runs of text in changing 256 and true colors", genSGR},
	{"cjk", "Japanese text with some ASCII (wide characters)", genCJK},
	{"wrap", "lines of 8 KiB that wrap many times", genWrap},
	{"cursor", "full-screen redraws by cursor moves in 80x24, no scrolling", genCursor},
}

func genAll(dir string, size int) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, g := range generators {
		path := filepath.Join(dir, g.name+".txt")
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		w := bufio.NewWriterSize(f, 1<<20)
		// A fixed seed: every run and every terminal gets the same bytes.
		g.gen(w, rand.New(rand.NewPCG(1, uint64(len(g.name)))), size)
		if err := w.Flush(); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fmt.Printf("%-8s %s: %s\n", g.name, g.what, path)
	}
	return nil
}

const printable = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"

func randText(r *rand.Rand, b []byte, n int) []byte {
	for range n {
		b = append(b, printable[r.IntN(len(printable))])
	}
	return b
}

func genASCII(w *bufio.Writer, r *rand.Rand, size int) {
	var line []byte
	for n := 0; n < size; {
		line = randText(r, line[:0], 10+r.IntN(110))
		line = append(line, '\n')
		w.Write(line)
		n += len(line)
	}
}

func genSGR(w *bufio.Writer, r *rand.Rand, size int) {
	var b []byte
	for n := 0; n < size; {
		b = b[:0]
		for range 10 + r.IntN(20) {
			if r.IntN(2) == 0 {
				b = fmt.Appendf(b, "\x1b[38;5;%d;48;5;%dm", r.IntN(256), r.IntN(256))
			} else {
				b = fmt.Appendf(b, "\x1b[38;2;%d;%d;%dm", r.IntN(256), r.IntN(256), r.IntN(256))
			}
			if r.IntN(4) == 0 {
				b = append(b, "\x1b[1m"...)
			}
			b = randText(r, b, 1+r.IntN(6))
		}
		b = append(b, "\x1b[0m\n"...)
		w.Write(b)
		n += len(b)
	}
}

// cjkRunes are common kanji, hiragana and katakana, all double width.
var cjkRunes = []rune("日本語の文字を表示する端末で速さを測るためにこの文章を繰り返し出力しますあいうえおかきくけこアイウエオカキクケコ漢字仮名交じり文")

func genCJK(w *bufio.Writer, r *rand.Rand, size int) {
	var b []byte
	for n := 0; n < size; {
		b = b[:0]
		for range 5 + r.IntN(50) {
			if r.IntN(8) == 0 {
				b = append(b, ' ')
				b = randText(r, b, 1+r.IntN(8))
				b = append(b, ' ')
			} else {
				b = append(b, string(cjkRunes[r.IntN(len(cjkRunes))])...)
			}
		}
		b = append(b, '\n')
		w.Write(b)
		n += len(b)
	}
}

func genWrap(w *bufio.Writer, r *rand.Rand, size int) {
	var b []byte
	for n := 0; n < size; {
		b = randText(r, b[:0], 8<<10)
		b = append(b, '\n')
		w.Write(b)
		n += len(b)
	}
}

func genCursor(w *bufio.Writer, r *rand.Rand, size int) {
	var b []byte
	w.WriteString("\x1b[H\x1b[2J")
	for n := 0; n < size; {
		b = b[:0]
		// One "frame": a few dozen updates at random places, then the
		// cursor back home.
		for range 40 {
			row, col := 1+r.IntN(24), 1+r.IntN(60)
			b = fmt.Appendf(b, "\x1b[%d;%dH\x1b[3%dm", row, col, r.IntN(8))
			b = randText(r, b, 1+r.IntN(20))
		}
		b = append(b, "\x1b[0m\x1b[H"...)
		w.Write(b)
		n += len(b)
	}
	w.WriteString("\x1b[2J\x1b[H")
}

// summary reads DIR/results.tsv (written by inner.sh and run.sh) and
// prints Markdown tables: throughput per file and terminal, memory, and
// dtty's own counts when it ran with -stats.
func summary(out io.Writer, dir string) error {
	f, err := os.Open(filepath.Join(dir, "results.tsv"))
	if err != nil {
		return err
	}
	defer f.Close()
	type key struct{ term, file string }
	speeds := map[key][]float64{}
	pss := map[key]float64{} // file is "idle" or "loaded"
	sizes := map[string]string{}
	var terms, files []string
	seen := map[string]bool{}
	add := func(list *[]string, s string) {
		if !seen[s] {
			seen[s] = true
			*list = append(*list, s)
		}
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		c := strings.Split(sc.Text(), "\t")
		switch {
		case len(c) == 5 && c[0] == "cat":
			// cat TERM FILE BYTES NS
			bytes, err1 := strconv.ParseFloat(c[3], 64)
			ns, err2 := strconv.ParseFloat(c[4], 64)
			if err1 != nil || err2 != nil || ns <= 0 {
				continue
			}
			add(&terms, "t:"+c[1])
			add(&files, "f:"+c[2])
			k := key{c[1], c[2]}
			speeds[k] = append(speeds[k], bytes/(1<<20)/(ns/1e9))
		case len(c) == 4 && c[0] == "pss":
			// pss TERM idle|loaded KB
			if v, err := strconv.ParseFloat(c[3], 64); err == nil {
				pss[key{c[1], c[2]}] = v
			}
		case len(c) == 3 && c[0] == "size":
			// size TERM "ROWS COLS"
			sizes[c[1]] = c[2]
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	strip := func(l []string) []string {
		out := make([]string, len(l))
		for i, s := range l {
			out[i] = s[2:]
		}
		return out
	}
	terms, files = strip(terms), strip(files)

	fmt.Fprintln(out, "## Throughput (MiB/s, median of the runs; min-max in parentheses)")
	fmt.Fprintln(out)
	fmt.Fprintf(out, "| file | %s |\n", strings.Join(terms, " | "))
	fmt.Fprintf(out, "|---|%s\n", strings.Repeat("---|", len(terms)))
	for _, file := range files {
		row := []string{file}
		for _, t := range terms {
			v := speeds[key{t, file}]
			if len(v) == 0 {
				row = append(row, "-")
				continue
			}
			sort.Float64s(v)
			row = append(row, fmt.Sprintf("%.1f (%.1f-%.1f)", median(v), v[0], v[len(v)-1]))
		}
		fmt.Fprintf(out, "| %s |\n", strings.Join(row, " | "))
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "## Memory (Pss, MiB) and window size")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "| terminal | idle | after the runs | rows cols |")
	fmt.Fprintln(out, "|---|---|---|---|")
	for _, t := range terms {
		cell := func(state string) string {
			if v, ok := pss[key{t, state}]; ok {
				return fmt.Sprintf("%.1f", v/1024)
			}
			return "-"
		}
		fmt.Fprintf(out, "| %s | %s | %s | %s |\n", t, cell("idle"), cell("loaded"), sizes[t])
	}

	st, err := os.ReadFile(filepath.Join(dir, "dtty.stderr"))
	if err == nil {
		var lines []string
		for _, l := range strings.Split(string(st), "\n") {
			if rest, ok := strings.CutPrefix(l, "dtty-stats "); ok {
				k, v, _ := strings.Cut(rest, " ")
				lines = append(lines, fmt.Sprintf("| %s | %s |", k, v))
			}
		}
		if len(lines) > 0 {
			fmt.Fprintln(out)
			fmt.Fprintln(out, "## dtty -stats (whole run)")
			fmt.Fprintln(out)
			fmt.Fprintln(out, "| key | value |")
			fmt.Fprintln(out, "|---|---|")
			for _, l := range lines {
				fmt.Fprintln(out, l)
			}
		}
	}
	return nil
}

func median(v []float64) float64 {
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}

// latency reads the file ntw writes for "ntwctl latency start FILE"
// (app, path, then commit, submit and present in ms from the key press)
// and prints the median and 95th percentile of each per program.
func latency(out io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	type key struct{ app, path string }
	var order []key
	vals := map[key]*[3][]float64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		c := strings.Split(sc.Text(), "\t")
		if len(c) != 5 || strings.HasPrefix(c[0], "#") {
			continue
		}
		k := key{c[0], c[1]}
		v := vals[k]
		if v == nil {
			v = &[3][]float64{}
			vals[k] = v
			order = append(order, k)
		}
		for i := range 3 {
			if x, err := strconv.ParseFloat(c[2+i], 64); err == nil {
				v[i] = append(v[i], x)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	fmt.Fprintln(out, "## Input latency (ms from the key press; median / 95th percentile)")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "| app_id | path | presses | client commit | ntw output commit | on screen |")
	fmt.Fprintln(out, "|---|---|---|---|---|---|")
	for _, k := range order {
		v := vals[k]
		row := []string{k.app, k.path, fmt.Sprint(len(v[0]))}
		for i := range 3 {
			sort.Float64s(v[i])
			row = append(row, fmt.Sprintf("%.1f / %.1f", median(v[i]), percentile(v[i], 0.95)))
		}
		fmt.Fprintf(out, "| %s |\n", strings.Join(row, " | "))
	}
	return nil
}

// percentile returns the p-th quantile of sorted v (nearest rank).
func percentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	i := int(p*float64(len(v))+0.5) - 1
	return v[max(0, min(i, len(v)-1))]
}
