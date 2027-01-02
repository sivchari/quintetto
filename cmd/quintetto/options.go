package main

import (
	"errors"
	"flag"
	"fmt"

	"github.com/sivchari/go-quint"
)

func commandArgs(args []string) (string, string, quint.Options, error) {
	usage := errors.New("usage: quintetto {init|generate|check|test} [flags] path/to/model.qnt")
	options := quint.Options{Seed: 42, MaxSteps: 20, MaxSamples: 16, NTraces: 16}
	if len(args) == 0 {
		return "", "", options, usage
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	switch command {
	case "init":
		flags.StringVar(&options.Main, "main", "", "entry module to scaffold")
	case "generate", "test":
		flags.StringVar(&options.Backend, "backend", "", "Quint evaluator (typescript or rust, default typescript)")
		flags.StringVar(&options.Main, "main", "", "entry module to simulate")
		flags.IntVar(&options.MaxSamples, "max-samples", options.MaxSamples, "maximum number of simulation runs")
		flags.IntVar(&options.MaxSteps, "max-steps", options.MaxSteps, "maximum transitions in each run")
		flags.IntVar(&options.NTraces, "n-traces", options.NTraces, "number of runs to retain")
		flags.Uint64Var(&options.Seed, "seed", options.Seed, "simulation seed")
	case "check":
	default:
		return "", "", options, usage
	}
	if err := flags.Parse(args[1:]); err != nil {
		return "", "", options, err
	}
	if flags.NArg() != 1 {
		return "", "", options, usage
	}
	switch options.Backend {
	case "", "typescript":
		options.Backend = ""
	case "rust":
	default:
		return "", "", options, fmt.Errorf("unknown Quint backend %q: expected typescript or rust", options.Backend)
	}
	traceLimitSet := false
	flags.Visit(func(f *flag.Flag) {
		traceLimitSet = traceLimitSet || f.Name == "n-traces"
	})
	if !traceLimitSet {
		options.NTraces = min(options.NTraces, options.MaxSamples)
	}
	const maxSafeInteger = 1<<53 - 1
	if options.MaxSteps < 1 || int64(options.MaxSteps) > maxSafeInteger ||
		options.MaxSamples < 1 || int64(options.MaxSamples) > maxSafeInteger ||
		options.NTraces < 1 || options.NTraces > options.MaxSamples {
		return "", "", options, fmt.Errorf("expected positive limits, with n-traces <= max-samples and limits <= %d", maxSafeInteger)
	}
	return command, flags.Arg(0), options, nil
}
