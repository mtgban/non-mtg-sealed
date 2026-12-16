// Command sealedids checks, builds and proposes the store ids of non-Magic
// sealed products.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mtgban/go-mtgban/matcher"

	"github.com/mtgban/non-mtg-sealed/internal/associate"
	"github.com/mtgban/non-mtg-sealed/internal/atomicfile"
	"github.com/mtgban/non-mtg-sealed/internal/check"
	"github.com/mtgban/non-mtg-sealed/internal/datastore"
	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/output"
	"github.com/mtgban/non-mtg-sealed/internal/propose"
	"github.com/mtgban/non-mtg-sealed/internal/stores"
)

const usage = `usage: sealedids <command> [flags]

commands:
  validate   check the set files of a game (magic too)
  build      write a game's output file from its set files
  propose    propose store ids from each store's sealed catalog
  associate  settle review.yaml's entries by hand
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
	}
	fmt.Fprintf(stderr, "sealedids: unknown command %q\n\n", args[0])
	fmt.Fprint(stderr, usage)
	return 2
}

// idGames are the games validate and build accept: the datastore's games and
// Magic, whose files are kept by hand. propose and associate keep to
// datastore.Games.
var idGames = append(slices.Clone(datastore.Games), idfile.Magic)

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

// build writes a game's output file from its set files.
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
	if *game == idfile.Magic {
		body, err = buildMagic(g, *store, stdout)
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
	return 0
}

// buildMagic keys Magic's files by the uuids of the AllPrintings file at
// path, printing what the files repeat of it or contradict to stdout.
func buildMagic(g *idfile.Game, path string, stdout io.Writer) ([]byte, error) {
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
	body, rep, err := output.BuildMagic(g, products)
	for _, line := range rep.Redundant {
		fmt.Fprintf(stdout, "redundant: %s\n", line)
	}
	for _, line := range rep.Conflicts {
		fmt.Fprintf(stdout, "conflict: %s\n", line)
	}
	return body, err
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

// storeList is the stores propose walks; tests swap it for fakes.
var storeList = stores.All

// proposeIDs syncs a game's files to its datastore, then folds in what each
// store's matching answers for its sealed catalog.
func proposeIDs(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("propose", flag.ContinueOnError)
	game := set.String("game", "", "the game to propose ids for")
	store := set.String("datastore", "", "the datastore file to sync from and match against")
	data := set.String("data", "data", "the directory holding each game's set files")
	only := set.String("stores", "", "a comma list of the stores to ask, by id name (default: every store with the game)")
	floor := set.Int("floor", propose.DefaultFloor, "the percent of a complete store's ids on products its catalog must mention, 0 for no check")
	allow := set.String("allow", "", "a store, by id name, to let past the limits on one run's changes")
	if code := parseFlags(set, args, stderr, game, datastore.Games); code >= 0 {
		return code
	}
	if *store == "" {
		fmt.Fprintln(stderr, "sealedids: propose needs -datastore")
		return 2
	}
	if *allow != "" && !slices.Contains(idfile.Stores, *allow) {
		fmt.Fprintf(stderr, "sealedids: -allow: unknown store %q, want one of %v\n", *allow, idfile.Stores)
		return 2
	}
	if *floor < 0 || *floor > 100 {
		fmt.Fprintf(stderr, "sealedids: -floor must be 0 to 100, got %d\n", *floor)
		return 2
	}
	given := false
	set.Visit(func(f *flag.Flag) { given = given || f.Name == "stores" })
	asked, err := pickStores(*game, *only, given)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 2
	}
	dir := filepath.Join(*data, *game)
	g, err := idfile.Load(dir)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	products, err := readDatastore(*store, *game)
	if err != nil {
		fmt.Fprintf(stderr, "sealedids: %v\n", err)
		return 1
	}
	report := check.Sync(g, products)
	printSync(stdout, *game, report)
	absent := absentProducts(g, report, products)

	failed := false
	if len(asked) > 0 {
		b, err := openBackend(*store, *game)
		if err != nil {
			fmt.Fprintf(stderr, "sealedids: %v\n", err)
			return 1
		}
		ctx := context.Background()
		for _, s := range asked {
			matches, err := s.Match(ctx, b, os.Getenv)
			if err != nil {
				fmt.Fprintf(stderr, "sealedids: %s failed: %v\n", s.IDName, err)
				failed = true
				continue
			}
			answers := stores.Answers(b, matches)
			if s.Complete {
				if err := propose.ShortPull(g, s.IDName, answers, *floor); err != nil {
					fmt.Fprintf(stderr, "sealedids: %s failed: %v\n", s.IDName, err)
					failed = true
					continue
				}
			}
			next := g.Clone()
			st := propose.Apply(next, s.IDName, answers, absent)
			if err := propose.TooMany(g, s.IDName, st); err != nil && s.IDName != *allow {
				fmt.Fprintf(stderr, "sealedids: %s failed: %v\n", s.IDName, err)
				failed = true
				continue
			}
			g = next
			fmt.Fprintf(stdout, "%s: %d answers, %d proposed, %d known, %d in review, %d withdrawn, %d unwritable\n",
				s.IDName, len(matches), st.Proposed, st.Known, st.Reviewed, st.Withdrawn, st.Unwritable)
		}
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

// absentProducts are the products of g whose proposed ids the stores cannot
// judge today: gone from the datastore, created and not published, or
// adopted, this run or while the datastore still publishes the created entry.
func absentProducts(g *idfile.Game, report check.Report, products []datastore.Product) map[idfile.Ref]bool {
	absent := map[idfile.Ref]bool{}
	for _, id := range report.Gone {
		set, name, ok := g.Find(idfile.TCGplayerID, id)
		if ok {
			absent[idfile.Ref{SetCode: set, Name: name}] = true
		}
	}
	for _, ref := range report.Adopted {
		absent[ref] = true
	}
	published := map[idfile.Ref]bool{} // datastore entries with no TCGplayer id
	for _, p := range products {
		if p.TCGplayerID == 0 {
			published[idfile.Ref{SetCode: p.SetCode, Name: p.Name}] = true
		}
	}
	for code, list := range g.Sets {
		for name, p := range list {
			ref := idfile.Ref{SetCode: code, Name: name}
			if _, catalog := p.Identifiers[idfile.TCGplayerID]; catalog == published[ref] {
				absent[ref] = true
			}
		}
	}
	return absent
}

// pickStores returns the stores to ask, in store order: those named in the
// comma list only, or with no list given every store that has game.
func pickStores(game, only string, given bool) ([]stores.Store, error) {
	var named []string
	for _, name := range strings.Split(only, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !slices.Contains(idfile.Stores, name) {
			return nil, fmt.Errorf("-stores: unknown store %q, want some of %v", name, idfile.Stores)
		}
		named = append(named, name)
	}
	if given && len(named) == 0 {
		return nil, fmt.Errorf("-stores names no store, want some of %v", idfile.Stores)
	}
	var out []stores.Store
	for _, s := range storeList {
		if len(named) > 0 && !slices.Contains(named, s.IDName) {
			continue
		}
		if slices.Contains(s.Games, game) {
			out = append(out, s)
		}
	}
	for _, name := range named {
		if !slices.ContainsFunc(out, func(s stores.Store) bool { return s.IDName == name }) {
			return nil, fmt.Errorf("-stores: %s has no %s products", name, game)
		}
	}
	return out, nil
}

// openBackend loads the datastore into the matcher with its store ids
// dropped, so every store's matching answers afresh rather than from them.
func openBackend(path, game string) (*matcher.Backend, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// The stripped copy is streamed, never held whole. CloseWithError on a
	// pipe always returns nil.
	pr, pw := io.Pipe()
	copied := make(chan error, 1)
	go func() {
		err := stores.WithoutStoreIDs(f, pw)
		_ = pw.CloseWithError(err)
		copied <- err
	}()
	b, err := matcher.Open(matcher.Game(game), pr)
	// Unblocks the copy if the loader stopped reading early.
	_ = pr.CloseWithError(errors.New("the loader stopped reading"))
	copyErr := <-copied
	if err != nil {
		return nil, fmt.Errorf("%s: loading the %s datastore: %w", path, game, err)
	}
	if copyErr != nil {
		return nil, fmt.Errorf("%s: %w", path, copyErr)
	}
	if err := storeIDsLeft(b); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return b, nil
}

// storeIDsLeft names a sealed product that still holds a store id once the
// copy dropped them, as a key spelled in another case would leave it.
func storeIDsLeft(b *matcher.Backend) error {
	for _, uuid := range b.GetSealedUUIDs() {
		co, err := b.GetUUID(uuid)
		if err != nil {
			return fmt.Errorf("sealed product %s: %w", uuid, err)
		}
		for _, store := range idfile.StoresFor(string(b.Game)) {
			if id := co.Identifiers[store]; id != "" {
				return fmt.Errorf("sealed product %s (%s) still holds %s %q after the store ids were dropped", uuid, co.Name, store, id)
			}
		}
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

// associateIDs walks a game's review entries, of one store or all, and
// lets a person settle each, saving the game after every change.
func associateIDs(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("associate", flag.ContinueOnError)
	game := set.String("game", "", "the game to settle review entries of")
	data := set.String("data", "data", "the directory holding each game's set files")
	only := set.String("store", "", "the one store to settle, by id name (default: every store)")
	store := set.String("datastore", "", "a datastore file; a created product then takes only a set code it has")
	if code := parseFlags(set, args, stderr, game, datastore.Games); code >= 0 {
		return code
	}
	if *only != "" && !slices.Contains(idfile.Stores, *only) {
		fmt.Fprintf(stderr, "sealedids: -store: unknown store %q, want one of %v\n", *only, idfile.Stores)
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
	if *store != "" {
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
