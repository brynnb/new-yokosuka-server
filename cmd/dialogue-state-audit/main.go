// dialogue-state-audit validates newline-delimited stored snapshots on stdin.
// It reports counts only and never writes to a database or prints player data.
package main

import (
	"bufio"
	"fmt"
	"os"

	"github.com/brynnb/new-yokosuka-server/internal/dialoguestate"
)

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 65536), 1024*1024)
	count := 0
	for scanner.Scan() {
		count++
		if _, err := dialoguestate.DecodeStored(scanner.Bytes()); err != nil {
			fmt.Fprintf(os.Stderr, "snapshot row %d: %v\n", count, err)
			os.Exit(1)
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Validated %d stored dialogue snapshots\n", count)
}
