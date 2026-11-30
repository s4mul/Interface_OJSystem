package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"judge_server/internal/supervisor"
)

func main() {
	var options supervisor.Options
	flag.DurationVar(&options.TimeLimit, "time-limit", time.Second, "wall-clock limit")
	flag.StringVar(&options.ReportPath, "report", "", "protected metadata path")
	flag.StringVar(&options.WorkDir, "workdir", "/work", "program working directory")
	flag.Parse()
	options.Command = flag.Args()
	if err := supervisor.Run(options); err != nil {
		fmt.Fprintln(os.Stderr, "supervisor:", err)
		os.Exit(125)
	}
}
