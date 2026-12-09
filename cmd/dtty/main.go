// Command dtty is a simple terminal emulator built on libghostty-vt.
//
// For now it only checks that libghostty-vt is linked correctly: it feeds
// a short VT sequence to a terminal and prints the result as plain text.
package main

import (
	"fmt"
	"log"

	"go.mitchellh.com/libghostty"
)

func main() {
	term, err := libghostty.NewTerminal(libghostty.WithSize(80, 24))
	if err != nil {
		log.Fatal(err)
	}
	defer term.Close()

	fmt.Fprintf(term, "Hello, \033[1;32mdtty\033[0m!\r\n")

	f, err := libghostty.NewFormatter(term,
		libghostty.WithFormatterFormat(libghostty.FormatterFormatPlain),
		libghostty.WithFormatterTrim(true),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()

	out, err := f.FormatString()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(out)
	fmt.Printf("libghostty-vt %s (headers %s)\n",
		libghostty.Version(), libghostty.HeaderVersion)
}
