// Command sealedids checks and builds the store ids of non-Magic sealed
// products.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/mtgban/non-mtg-sealed/internal/atomicfile"
	"github.com/mtgban/non-mtg-sealed/internal/check"
	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/output"
)

const usage = `usage: sealedids <command> [flags]

commands:
  validate   check the set files of a game
  build      write a game's output file from its set files
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run dispatches on the first argument and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "validate":
		return validate(args[1:], stdout, stderr)
	case "build":
		return build(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "sealedids: unknown command %q\n\n", args[0])
	fmt.Fprint(stderr, usage)
	return 2
}

// parseFlags parses args into set, which reports to stderr. It returns the
// exit code to stop with, or -1 to go on.
func parseFlags(set *flag.FlagSet, args []string, stderr io.Writer, game *string) int {
	set.SetOutput(stderr)
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "sealedids: unexpected argument %q\n\n", set.Arg(0))
		fmt.Fprint(stderr, usage)
		return 2
	}
	if !slices.Contains(datastore.Games, *game) {
		fmt.Fprintf(stderr, "sealedids: -game must be one of %v, got %q\n", datastore.Games, *game)
		return 2
	}
	return -1
}

// validate keeps a game's set files in step with its datastore and checks them.
func validate(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("validate", flag.ContinueOnError)
	game := set.String("game", "", "the game to check")
	store := set.String("datastore", "", "a datastore file to sync from")
	data := set.String("data", "data", "the directory holding each game's set files")
	if code := parseFlags(set, args, stderr, game); code >= 0 {
		return code
	}
	dir := filepath.Join(*data, *game)
	// Only a sync may start a game's directory; otherwise a typo in -data
	// would be saved as a new, empty game.
	if *store == "" {
		if err := checkDir(dir); err != nil {
			fmt.Fprintf(stderr, "sealedids: %v\n", err)
			return 1
		}
	}
	g, err := idfile.Load(dir)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	if *store != "" {
		products, err := readDatastore(*store, *game)
		if err != nil {
			fmt.Fprintf(stderr, "sealedids: %v\n", err)
			return 1
		}
		if len(products) == 0 {
			fmt.Fprintf(stderr, "sealedids: %s: the datastore lists no sealed products\n", *store)
			return 1
		}
		r := check.Sync(g, products)
		fmt.Fprintf(stdout, "%s: %d added, %d renamed, %d moved, %d gone\n", *game, r.Added, r.Renamed, r.Moved, len(r.Gone))
		for _, id := range r.Gone {
			fmt.Fprintf(stdout, "gone: %d\n", id)
		}
	}
	if problems := check.Verify(g); len(problems) > 0 {
		printProblems(stderr, problems)
		return 1
	}
	if err := g.Save(dir); err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	return 0
}

func readDatastore(path, game string) ([]datastore.Product, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	products, err := datastore.Read(f, game)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return products, nil
}

func printProblems(stderr io.Writer, problems []string) {
	for _, p := range problems {
		fmt.Fprintf(stderr, "sealedids: %s\n", p)
	}
}

// build writes a game's output file from its set files.
func build(args []string, _, stderr io.Writer) int {
	set := flag.NewFlagSet("build", flag.ContinueOnError)
	game := set.String("game", "", "the game to build")
	data := set.String("data", "data", "the directory holding each game's set files")
	out := set.String("out", "outputs", "the directory to write the output file in")
	if code := parseFlags(set, args, stderr, game); code >= 0 {
		return code
	}
	dir := filepath.Join(*data, *game)
	if err := checkDir(dir); err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	g, err := idfile.Load(dir)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	if problems := check.Verify(g); len(problems) > 0 {
		printProblems(stderr, problems)
		return 1
	}
	body, err := output.Build(g)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	if err := writeOutput(filepath.Join(*out, *game+".json"), body); err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	return 0
}

// checkDir reports a game directory that is missing or not a directory.
func checkDir(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s does not exist (check -data and -game)", dir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}

// writeOutput writes the output file, creating its directory first.
func writeOutput(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(path, data)
}
