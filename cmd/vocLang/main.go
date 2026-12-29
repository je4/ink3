// Package main provides a CLI utility that reads vocabulary terms from a text
// file, deduplicates and sorts them, and prints TOML localization entries with
// German-transliterated slug keys.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"github.com/gosimple/slug"
	"log"
	"os"
	"slices"
	"strings"
)

var fname = flag.String("f", "", "file to slugify")

// main reads lines from the file passed via -f, normalizes and deduplicates
// them, and prints `voc_<slug> = "<original>"` lines to stdout.
func main() {
	flag.Parse()
	fp, err := os.Open(*fname)
	if err != nil {
		log.Fatal(err)
	}
	defer fp.Close()
	scanner := bufio.NewScanner(fp)
	vals := []string{}
	for scanner.Scan() {
		str := scanner.Text()
		str = strings.TrimSpace(str)
		if str == "" {
			continue
		}
		vals = append(vals, str)
	}
	slices.Sort(vals)
	vals = slices.Compact(vals)
	for _, str := range vals {
		fmt.Printf("voc_%s = \"%s\"\n", strings.ReplaceAll(slug.MakeLang(str, "de"), "-", "_"), str)
	}

	if err := scanner.Err(); err != nil {
		log.Fatal(err)
	}
}
