package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	loadSchema()
	query := strings.Join(os.Args[1:], " ")
	if err := run(detectChannel(), query); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
