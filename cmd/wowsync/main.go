package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/dlarmor/WoWSync/internal/scanner"
	"os"
)

func main() {
	root := flag.String("root", ".", "WoW root")
	flag.Parse()
	inv, err := scanner.Scan(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(inv, "", "  ")
	fmt.Println(string(b))
}
