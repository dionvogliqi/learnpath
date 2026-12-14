// Command scrublogs copies Claude Code session logs into a folder that is safe to publish.
//
// It reads every .jsonl and .json file under -in (the SessionEnd hook copies transcripts there),
// removes paths, emails, keys, account IDs, images and the private terms listed one per line in
// -terms, and writes the result under -out with the same layout:
//
//	go run ./tools/scrublogs
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	in := flag.String("in", ".session-logs/raw", "folder with the raw transcripts")
	out := flag.String("out", "agent-logs", "folder to write the scrubbed logs to")
	termsFile := flag.String("terms", ".session-logs/terms.txt", "file with private terms to redact, one per line (optional)")
	flag.Parse()

	if err := run(*in, *out, *termsFile); err != nil {
		fmt.Fprintln(os.Stderr, "scrublogs:", err)
		os.Exit(1)
	}
}

func run(in, out, termsFile string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("home dir: %w", err)
	}
	terms, err := readTerms(termsFile)
	if err != nil {
		return err
	}
	s := newScrubber(home, terms)

	n := 0
	err = filepath.WalkDir(in, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if ext := filepath.Ext(path); ext != ".jsonl" && ext != ".json" {
			return nil
		}
		rel, err := filepath.Rel(in, path)
		if err != nil {
			return err
		}
		n++
		return scrubFile(s, path, filepath.Join(out, rel))
	})
	if err != nil {
		return err
	}
	fmt.Printf("scrubbed %d files into %s\n", n, out)
	return nil
}

func readTerms(name string) ([]string, error) {
	b, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("terms: %w", err)
	}
	var terms []string
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			terms = append(terms, line)
		}
	}
	return terms, nil
}

// scrubFile writes a scrubbed copy of src to dst, one JSON value per line.
func scrubFile(s *scrubber, src, dst string) (err error) {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	w, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := w.Close(); err == nil {
			err = cerr
		}
	}()

	r := bufio.NewReader(f)
	bw := bufio.NewWriter(w)
	for lineNo := 1; ; lineNo++ {
		raw, readErr := r.ReadBytes('\n')
		if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
			clean, err := s.line([]byte(trimmed))
			if err != nil {
				return fmt.Errorf("%s:%d: %w", src, lineNo, err)
			}
			bw.Write(clean)
			bw.WriteByte('\n')
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return fmt.Errorf("%s: %w", src, readErr)
		}
	}
	return bw.Flush()
}
