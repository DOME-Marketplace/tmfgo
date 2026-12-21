package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/DOME-Marketplace/tmfgo/e2etests/harness"
)

func main() {
	os.Exit(run())
}

func run() int {
	verbose := flag.Bool("v", false, "verbose diagnostic mode (sets E2E_VERBOSE=1 and passes -v to go test)")
	mode := flag.String("mode", "", "E2E mode: standalone, dome_dev, or both (sets E2E_MODE)")
	target := flag.String("target", "", "external target base URL (sets E2E_TARGET_URL)")
	race := flag.Bool("race", false, "pass -race to go test")
	runPattern := flag.String("run", "", "pass -run <pattern> to go test")
	count := flag.String("count", "1", "pass -count=<count> to go test")
	timeout := flag.String("timeout", "120s", "pass -timeout=<timeout> to go test")
	reportOut := flag.String("report", "", "optional path to persist the JSONL CTK report file")
	flag.Parse()

	reportPath := strings.TrimSpace(*reportOut)
	if reportPath == "" {
		tmp, err := os.CreateTemp("", "tmf-ctk-report-*.jsonl")
		if err != nil {
			fmt.Fprintf(os.Stderr, "ctk: failed to create temp report file: %v\n", err)
			return 1
		}
		reportPath = tmp.Name()
		if err := tmp.Close(); err != nil {
			_ = os.Remove(reportPath)
			fmt.Fprintf(os.Stderr, "ctk: failed to close temp report file: %v\n", err)
			return 1
		}
		defer os.Remove(reportPath)
	} else {
		if err := os.WriteFile(reportPath, nil, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "ctk: failed to initialize report file %q: %v\n", reportPath, err)
			return 1
		}
	}

	args := []string{"test"}
	if *verbose {
		args = append(args, "-v")
	}
	if *race {
		args = append(args, "-race")
	}
	if *count != "" {
		args = append(args, "-count="+*count)
	}
	if *timeout != "" {
		args = append(args, "-timeout="+*timeout)
	}
	if *runPattern != "" {
		args = append(args, "-run", *runPattern)
	}

	pkgs := flag.Args()
	if len(pkgs) == 0 {
		pkgs = []string{"./e2etests/..."}
	}
	args = append(args, pkgs...)

	env := os.Environ()
	env = setEnv(env, "E2E_REPORT_FILE", reportPath)
	if *verbose {
		env = setEnv(env, "E2E_VERBOSE", "1")
	}
	if m := strings.TrimSpace(*mode); m != "" {
		env = setEnv(env, "E2E_MODE", m)
	}
	if tgt := strings.TrimSpace(*target); tgt != "" {
		env = setEnv(env, "E2E_TARGET_URL", tgt)
	}

	cmd := exec.Command("go", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = env

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			fmt.Fprintf(os.Stderr, "ctk: failed to run go test: %v\n", err)
			exitCode = 1
		}
	}

	records, readErr := harness.ReadReportFile(reportPath)
	if readErr != nil {
		fmt.Fprintf(os.Stderr, "ctk: failed to read report file %q: %v\n", reportPath, readErr)
		if exitCode == 0 {
			exitCode = 1
		}
		return exitCode
	}

	fmt.Println()
	fmt.Print(harness.FormatConsolidatedSummary(records))
	return exitCode
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	for i, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}
