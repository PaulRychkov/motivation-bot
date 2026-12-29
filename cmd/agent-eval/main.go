package main

import (
	"fmt"
	"os"
	_ "time/tzdata"
)

const usage = `agent-eval plays dialog cases against the bot on a copy of real data.

  agent-eval run -world DIR -cases DIR|FILES -out DIR [-category c] [-id a,b*] [-dry]
  agent-eval snapshot -pg DIR -tasks tasks.db -pomodoro pomodoro.db -cutoff "2006-01-02 15:04" -out DIR
  agent-eval judge -in labelled.jsonl [-parallel N] [-times N]
  agent-eval case DIR`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = runCases(os.Args[2:])
	case "judge":
		err = weighDrafts(os.Args[2:])
	case "case":
		err = playCase(os.Args[2:])
	case "snapshot":
		err = buildSnapshot(os.Args[2:])
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-eval:", err)
		os.Exit(1)
	}
}
