// moderation-audit reads {id,name,text} JSON lines and emits review candidates.
// It never connects to or modifies a database. Output can contain offensive
// content and belongs in a private operator workspace, not the repository.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"

	"github.com/brynnb/new-yokosuka-server/internal/contentfilter"
)

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 65536), 1024*1024)
	// Review-only hints; these MUST NOT become automatic substring bans.
	hints := regexp.MustCompile(`(?i)sex|porn|rape|cum|cock|dick|nigg|fag|puss|cunt|suck|creampie|incest|pedo|anus|sphinct|tits|assho|hitler|nazi|\*{3,}|load|bust|sister`)
	for scanner.Scan() {
		var row struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		reason := contentfilter.RejectChat(row.Text)
		if row.Text == "" && contentfilter.OffensiveName(row.Name) {
			reason = "offensive-name"
		}
		if reason != "" || hints.MatchString(row.Name+" "+row.Text) {
			_ = json.NewEncoder(os.Stdout).Encode(struct {
				ID     int64  `json:"id"`
				Name   string `json:"name"`
				Text   string `json:"text,omitempty"`
				Reason string `json:"reason"`
			}{row.ID, row.Name, row.Text, reason})
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
