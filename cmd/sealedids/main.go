// Command sealedids checks, builds and proposes the store ids of sealed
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
	"strings"

	"github.com/mtgban/non-mtg-sealed/internal/associate"
	"github.com/mtgban/non-mtg-sealed/internal/atomicfile"
	"github.com/mtgban/non-mtg-sealed/internal/check"
	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/magic"
	"github.com/mtgban/non-mtg-sealed/internal/output"
	"github.com/mtgban/non-mtg-sealed/internal/prices"
	"github.com/mtgban/non-mtg-sealed/internal/propose"
)

const usage = `usage: sealedids <command> [flags]

commands:
  validate   check the set files of a game
  build      write a game's output file from its data files
  propose    propose the store ids found in the published prices
  associate  settle review.yaml's entries by hand
  games      list the games the other commands accept
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is runIn reading the keyboard from standard input.
func run(args []string, stdout, stderr io.Writer) int {
	return runIn(args, os.Stdin, stdout, stderr)
}

// runIn dispatches on the first argument and returns the exit code; only
// associate reads stdin.
func runIn(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "validate":
		return validate(args[1:], stdout, stderr)
	case "build":
		return build(args[1:], stdout, stderr)
	case "propose":
		return proposeIDs(args[1:], stdout, stderr)
	case "associate":
		return associateIDs(args[1:], stdin, stdout, stderr)
	case "games":
		return listGames(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "sealedids: unknown command %q\n\n", args[0])
	fmt.Fprint(stderr, usage)
	return 2
}

// idGames are the games every command accepts: the datastore's games and
// Magic, whose products come from MTGJSON.
var idGames = append(slices.Clone(datastore.Games), idfile.Magic)

// listGames prints idGames, one a line, for the workflows to loop over.
func listGames(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintf(stderr, "sealedids: unexpected argument %q\n\n", args[0])
		fmt.Fprint(stderr, usage)
		return 2
	}
	for _, game := range idGames {
		fmt.Fprintln(stdout, game)
	}
	return 0
}

// parseFlags parses args into set, which reports to stderr. It returns the
// exit code to stop with, or -1 to go on. game must be one of games.
func parseFlags(set *flag.FlagSet, args []string, stderr io.Writer, game *string, games []string) int {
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
	if !slices.Contains(games, *game) {
		fmt.Fprintf(stderr, "sealedids: -game must be one of %v, got %q\n", games, *game)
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
	if code := parseFlags(set, args, stderr, game, idGames); code >= 0 {
		return code
	}
	if *game == idfile.Magic && *store != "" {
		fmt.Fprintf(stderr, "sealedids: %s is not synced from a datastore\n", idfile.Magic)
		return 2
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
		printSync(stdout, *game, check.Sync(g, products))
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

func printSync(stdout io.Writer, game string, r check.Report) {
	fmt.Fprintf(stdout, "%s: %d added, %d renamed, %d moved, %d adopted, %d gone\n",
		game, r.Added, r.Renamed, r.Moved, len(r.Adopted), len(r.Gone))
	for _, ref := range r.Adopted {
		fmt.Fprintf(stdout, "adopted its TCGplayer id: %s\n", ref)
	}
	for _, ref := range r.Suffixed {
		fmt.Fprintf(stdout, "named with its TCGplayer id, as another product holds the name: %s\n", ref)
	}
	for _, id := range r.Gone {
		fmt.Fprintf(stdout, "gone: %s\n", id)
	}
	for _, ref := range r.NoSet {
		fmt.Fprintf(stdout, "created in a set the datastore has no product of: %s\n", ref)
	}
	for _, ref := range r.Unknown {
		fmt.Fprintf(stdout, "in the datastore with no TCGplayer id, and not in the files: %s\n", ref)
	}
}

// readDatastore reads a datastore's sealed products, refusing one that
// lists none.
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
	if len(products) == 0 {
		return nil, fmt.Errorf("%s: the datastore lists no sealed products", path)
	}
	return products, nil
}

func printProblems(stderr io.Writer, problems []string) {
	for _, p := range problems {
		fmt.Fprintf(stderr, "sealedids: %s\n", p)
	}
}

// build writes a game's output file from its set files and ignore.yaml.
func build(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("build", flag.ContinueOnError)
	game := set.String("game", "", "the game to build")
	data := set.String("data", "data", "the directory holding each game's set files")
	out := set.String("out", "outputs", "the directory to write the output file in")
	store := set.String("datastore", "", "magic only: the AllPrintings file whose products the output is keyed by")
	if code := parseFlags(set, args, stderr, game, idGames); code >= 0 {
		return code
	}
	if *game == idfile.Magic && *store == "" {
		fmt.Fprintf(stderr, "sealedids: build -game %s needs -datastore\n", idfile.Magic)
		return 2
	}
	if *game != idfile.Magic && *store != "" {
		fmt.Fprintf(stderr, "sealedids: -datastore is for -game %s only\n", idfile.Magic)
		return 2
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
	var body []byte
	var unsettled []string
	if *game == idfile.Magic {
		body, unsettled, err = buildMagic(g, *store, stdout, stderr)
	} else {
		body, err = output.Build(g)
	}
	if err != nil {
		printProblems(stderr, strings.Split(err.Error(), "\n"))
		return 1
	}
	if err := writeOutput(filepath.Join(*out, *game+".json"), body); err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	// Exit 4 tells the workflow the output is good to publish, and that a
	// person has something to move.
	if len(unsettled) > 0 {
		printProblems(stderr, unsettled)
		return 4
	}
	return 0
}

// buildMagic keys Magic's files by the uuids of the AllPrintings file at
// path, printing what the files repeat of it or contradict to stdout, and a
// warning to stderr when it lacks products of theirs. It returns the lines a
// person has to settle beside the output.
func buildMagic(g *idfile.Game, path string, stdout, stderr io.Writer) ([]byte, []string, error) {
	products, err := readMagic(path)
	if err != nil {
		return nil, nil, err
	}
	body, rep, err := output.BuildMagic(g, products)
	for _, line := range rep.Redundant {
		fmt.Fprintf(stdout, "redundant: %s\n", line)
	}
	for _, line := range rep.Conflicts {
		fmt.Fprintf(stdout, "conflict: %s\n", line)
	}
	for _, line := range rep.Gone {
		fmt.Fprintf(stdout, "gone: %s\n", line)
	}
	if n := len(rep.Gone); n > 0 {
		fmt.Fprintf(stderr, "sealedids: warning: %s: %d products left out, as the datastore no longer lists them; the log names them\n", idfile.Magic, n)
	}
	return body, rep.Unsettled, err
}

// readMagic reads the sealed products of an AllPrintings file, refusing one
// that lists none.
func readMagic(path string) ([]datastore.MagicProduct, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	products, err := datastore.ReadMagic(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(products) == 0 {
		return nil, fmt.Errorf("%s: the datastore lists no sealed products", path)
	}
	return products, nil
}

// fillMagic readies Magic's files against the AllPrintings file at path,
// printing the ids it drops.
func fillMagic(g *idfile.Game, path string, stdout io.Writer) (*magic.Catalog, error) {
	products, err := readMagic(path)
	if err != nil {
		return nil, err
	}
	catalog := magic.New(products)
	for _, line := range catalog.Fill(g) {
		fmt.Fprintf(stdout, "dropped, as MTGJSON settles it: %s\n", line)
	}
	return catalog, nil
}

// checkDir reports a game directory that is missing or not a directory.
func checkDir(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s does not exist (check -data, -prices and -game)", dir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}

// answerer turns one store's listings into the products they are priced as,
// and counts those priced as a product the datastore does not have.
type answerer func(store string, listings []prices.Listing) (answers []propose.Answer, unknown int)

// answersFor brings g in line with the datastore at path and answers from it.
// gives reports the store ids the datastore itself has, nil when it has none.
func answersFor(g *idfile.Game, path, game string, stdout io.Writer) (answers answerer, gives func(idfile.Ref, string) bool, err error) {
	if game == idfile.Magic {
		catalog, err := fillMagic(g, path, stdout)
		if err != nil {
			return nil, nil, err
		}
		return func(store string, listings []prices.Listing) ([]propose.Answer, int) {
			return catalog.Answers(g, store, listings)
		}, catalog.Gives, nil
	}
	products, err := readDatastore(path, game)
	if err != nil {
		return nil, nil, err
	}
	printSync(stdout, game, check.Sync(g, products))
	byID := make(map[string]datastore.Product, len(products))
	for _, p := range products {
		byID[p.ID] = p
	}
	return func(_ string, listings []prices.Listing) (answers []propose.Answer, unknown int) {
		for _, l := range listings {
			// Prices older than the datastore may name a product it dropped.
			if p, ok := byID[l.ProductID]; ok {
				answers = append(answers, propose.Answer{StoreID: l.StoreID, Product: p})
			} else {
				unknown++
			}
		}
		return answers, unknown
	}, nil, nil
}

// proposeIDs syncs a game's files to its datastore, then adds the store ids
// found in the price files under -prices.
func proposeIDs(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("propose", flag.ContinueOnError)
	game := set.String("game", "", "the game to propose ids for")
	store := set.String("datastore", "", "the datastore file to sync from and find the priced products in")
	data := set.String("data", "data", "the directory holding each game's set files")
	from := set.String("prices", "", "the directory holding the game's price files, one directory per scraper")
	if code := parseFlags(set, args, stderr, game, idGames); code >= 0 {
		return code
	}
	if *store == "" || *from == "" {
		fmt.Fprintln(stderr, "sealedids: propose needs -datastore and -prices")
		return 2
	}
	dir := filepath.Join(*data, *game)
	g, err := idfile.Load(dir)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	// A directory that is not there would read as a day with no prices.
	if err := checkDir(*from); err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	answers, gives, err := answersFor(g, *store, *game, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	failed := false
	// A warning asks for a look; it does not fail the run, as nothing the
	// files hold depends on a price being there.
	warn := func(format string, a ...any) {
		fmt.Fprintf(stderr, "sealedids: warning: %s %s\n", *game, fmt.Sprintf(format, a...))
	}
	var unpriced []string
	for _, s := range idfile.StoreList {
		listed := propose.NowListed(g, s.ID, gives)
		for _, line := range listed {
			fmt.Fprintln(stdout, line)
		}
		if n := len(listed); n > 0 {
			warn("%s: %d ignored ids have the name of a product; the log names them", s.ID, n)
		}
		listings, err := prices.Read(filepath.Join(*from, s.Scraper))
		if err != nil {
			fmt.Fprintf(stderr, "sealedids: %s failed: %v\n", s.ID, err)
			failed = true
			continue
		}
		if len(listings) == 0 {
			unpriced = append(unpriced, s.ID)
			if n := propose.Held(g, s.ID); n > 0 {
				warn("%s: no prices, though products hold %d of its ids", s.ID, n)
			}
			continue
		}
		found, unknown := answers(s.ID, listings)
		st := propose.Apply(g, s.ID, found)
		fmt.Fprintf(stdout, "%s: %d proposed, %d known, %d new in review, %d not placed\n",
			s.ID, st.Proposed, st.Known, st.Reviewed, st.Unplaced+unknown)
		for _, line := range st.Ignored {
			fmt.Fprintln(stdout, line)
		}
		if n := len(st.Ignored); n > 0 {
			warn("%s: %d ignored ids are still priced; the log names them", s.ID, n)
		}
		if st.Short() {
			warn("%s: its prices mention %d of the %d ids products hold, so they look short", s.ID, st.Priced, st.Held)
		}
	}
	if len(unpriced) > 0 {
		fmt.Fprintf(stdout, "no prices from %s\n", strings.Join(unpriced, ", "))
	}

	if problems := check.Verify(g); len(problems) > 0 {
		printProblems(stderr, problems)
		return 1
	}
	// Save writes file by file, so a failure may leave some written: exit 3
	// tells the workflow not to build or commit them.
	if err := g.Save(dir); err != nil {
		fmt.Fprintf(stderr, "sealedids: %v; the files may be partly written\n", err)
		return 3
	}
	if failed {
		return 1
	}
	return 0
}

// writeOutput writes the output file, creating its directory first.
func writeOutput(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(path, data)
}

// associateIDs walks a game's review entries, of one store or all, and
// lets a person settle each, saving the game after every change.
func associateIDs(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("associate", flag.ContinueOnError)
	game := set.String("game", "", "the game to settle review entries of")
	data := set.String("data", "data", "the directory holding each game's set files")
	only := set.String("store", "", "the one store to settle, by id name (default: every store)")
	store := set.String("datastore", "", "a datastore file, required for magic; a created product then takes only a set code it has")
	if code := parseFlags(set, args, stderr, game, idGames); code >= 0 {
		return code
	}
	if *only != "" && !slices.Contains(idfile.Stores, *only) {
		fmt.Fprintf(stderr, "sealedids: -store: unknown store %q, want one of %v\n", *only, idfile.Stores)
		return 2
	}
	if *game == idfile.Magic && *store == "" {
		fmt.Fprintf(stderr, "sealedids: associate -game %s needs -datastore\n", idfile.Magic)
		return 2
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
	var sets func(string) bool
	if *game == idfile.Magic {
		if _, err := fillMagic(g, *store, stdout); err != nil {
			fmt.Fprintf(stderr, "sealedids: %v\n", err)
			return 1
		}
	} else if *store != "" {
		products, err := readDatastore(*store, *game)
		if err != nil {
			fmt.Fprintf(stderr, "sealedids: %v\n", err)
			return 1
		}
		codes := map[string]bool{}
		for _, p := range products {
			codes[p.SetCode] = true
		}
		sets = func(code string) bool { return codes[code] }
	}
	if pending(g, *only) == 0 {
		if *only == "" {
			fmt.Fprintln(stdout, "nothing in review.yaml")
		} else {
			fmt.Fprintf(stdout, "nothing in review.yaml for %s\n", *only)
		}
		return 0
	}
	saveFailed := false
	n, err := associate.Run(g, *only, sets, stdin, stdout, func() error {
		err := g.Save(dir)
		saveFailed = err != nil
		return err
	})
	fmt.Fprintf(stdout, "%d settled, %d left in review\n", n, pending(g, *only))
	if err != nil {
		if saveFailed {
			fmt.Fprintf(stderr, "sealedids: %v; the files may be partly written\n", err)
			return 3
		}
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	return 0
}

// pending counts g's review entries of store, or of every store.
func pending(g *idfile.Game, store string) int {
	n := 0
	for _, r := range g.Review {
		if store == "" || r.Store == store {
			n++
		}
	}
	return n
}
