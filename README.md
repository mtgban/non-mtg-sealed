# non-mtg-sealed

The store ids of sealed products, for Magic and the other games: collected
every day from the prices bantool publishes, published the same day, and
corrected by people in the files here.

Magic's products come from MTGJSON, which carries most stores' ids already, so
the files under `data/magic/` hold only what it lacks. They work like the
other games' files, with these differences:

- They list only the products holding an id of ours. A product is MTGJSON's,
  by set and name; none is created here.
- An id MTGJSON gives to any product, or a store MTGJSON already has an id of
  on the product, is MTGJSON's to answer: `propose` leaves it out, and drops
  an id it proposed earlier once MTGJSON settles it.
- When MTGJSON renames or drops a product, the ids proposed on it stay in the
  file but leave the output, and move once a store prices them as a product
  MTGJSON has. An id confirmed by hand on such a product leaves the output
  too, and `build` exits 4 until a person moves it.
- The output is keyed by MTGJSON's uuids, so `build` and `associate` need
  `-datastore <AllPrintings.json>`, MTGJSON's file. `validate` takes none.

The other games (riftbound, lorcana, onepiece, yugioh, fleshandblood,
pokemon, gundam, palworld) carry one outside id only, the TCGplayer product
id, so every other store's sealed product used to be matched by its name
while the scrape ran: unreviewed, redone on every scrape, and a wrong answer
silently put one product's prices on another. This repository holds the match
for each product, so a scraper looks a product up by id.

## Layout

```
stores.yaml                  the stores: each one's id name and its scraper
data/<game>/<SETCODE>.yaml   the ids, one file per set, written by the tool, corrected by people
data/<game>/ignore.yaml      store products settled as not ours, by people or `associate`
data/<game>/review.yaml      store ids the tool could not settle, left for a person
outputs/<game>.json          written by `sealedids build`, published to B2, never committed
cmd/sealedids/               the tool
internal/                    the file format and its checks
```

## Adding a store

Add two lines to `stores.yaml`:

```yaml
- id: gamenerdzId
  scraper: gamenerdz_sealed
```

`id` is the name the store's ids go under, the one its scraper reads from a
product's identifiers. `scraper` is the scraper's name in bantool. It ends in
`_sealed`, as `sync` downloads the prices of those scrapers only, and it must
publish the store's own product id as each entry's `original_id`; go-mtgban's
`AGENTS.md`, "Adding a sealed scraper", says what else it has to do. The same
list serves every game: a game the scraper does not run for has no prices
from it, and nothing happens there. The files write ids in the order of the
list, so add a store at its end.

A set file holds its set code, then its products by name, sorted:

```yaml
code: ROF
products:
  Rise of the Floodborn Booster Box:
    identifiers:
      tcgplayerProductId: "543210"
      mcmId: "731234"
      csiId: "390123"
    proposed: [mcmId, csiId]
  Rise of the Floodborn Booster Box (Japanese):
    identifiers:
      mcmId: "799999"
```

- A product is its name within its set. A name is unique within its set
  file and holds plain quotes only (`'` and `"`, never `‘’“”`), as
  datastore-gen, the generator that publishes the datastores, writes names.
  It is valid UTF-8 with no control character (no tab, no line break), and
  a set's code is never empty.
- `identifiers` holds one id per name, always a quoted string:
  `tcgplayerProductId` first, then the stores in the order of `stores.yaml`.
  A name `stores.yaml` does not list is refused. `tcgplayerProductId` is the
  product's one TCGplayer identifier, not a store, and is a positive whole
  number; a store's id is any text, never empty and with no space around it.
  A store has at most one id on a product. A different print run or another
  language is a different product.
- One store id sits on at most one product of a game, and so does one
  `tcgplayerProductId`.
- A product with a `tcgplayerProductId` came from the datastore:
  `validate -datastore` and `propose` add it, rename it and move it to its
  set from the datastore, so nobody maintains its name. When TCGplayer
  lists two products of a set under one name, the second takes
  `<name> [<tcgplayerProductId>]` until the clash is gone.
- A product with no `tcgplayerProductId` was created here, for a store
  product TCGplayer does not list, and holds at least one store id. Its set
  and name are its identity: datastore-gen mints its id from them, so
  renaming or moving it publishes it under a new id. The slug of its name
  (lowercased, each run of characters outside `a-z0-9` one `-`, trimmed)
  is not empty, not all digits, and unique among the set's created
  products, and the name has no space around it. See "Created products"
  below.
- `proposed` lists, in store order, the stores whose id `propose` wrote and
  nobody has confirmed. It is left out when empty.
- A product no store carries holds only its `tcgplayerProductId`, so the
  files are also the list of what is still unmapped.

A set file is named after its code, `ROF.yaml`. A code with any character
outside A-Z, 0-9, `_` and `-` gets an escaped name, each such byte written as
`~` and two hex digits (`A/B` is `A~2FB.yaml`). A file whose name does not
match its `code` is refused, except one that differs only in case, which
the next save renames.

No file may hold a comment: every command that saves rewrites every file,
so a comment is refused rather than dropped.

`ignore.yaml` is a list of `{store, id, name, reason}`: a store product that is
not ours (an accessory, another language, not sealed), with the reason. The
reason goes in `reason`, never in a comment.

`review.yaml` is a list of `{store, id, name, reason}` too: a store id
`propose` could not settle, the product it was priced as, and why. An entry
also carries `hold: true` when `associate` replaced the id; a held id is
never proposed again until a person settles the entry. In both files an entry
lacking any of the four is refused, and every id is a quoted string, as in the
set files. One id is never in both files, nor
in either and on a product.

## Settling an id by hand

To map a store product, set its id in the `identifiers` of the product in the
set file, under the store's name, and leave the store out of `proposed`.
To confirm an id `propose` wrote, remove its store from `proposed`. To say a
store product is not ours, add it to the game's `ignore.yaml` with a reason.
Then run `sealedids validate` and commit the files;
CI refuses a pull request whose files are unsorted or cannot be built.

## Commands

Run them from the repository root, for example
`go run ./cmd/sealedids validate -game lorcana`.

All but `games` take `-game` (required) and `-data` (default `data`); `build` also takes
`-out` (default `outputs`). For `-game magic`, `build`, `propose` and
`associate` require `-datastore <AllPrintings.json>`, MTGJSON's file. Exit codes: 0 success; 1 a problem
with the files or the datastore, a store that failed, or for `associate`
input that could not be read; 2 a usage error; and for `propose` and
`associate` only 3, the files could not all be saved and may be partly
written; and for `build -game magic` only 4, the output is written but leaves
out ids a person has to move. A
`<data>/<game>` directory that does not exist is a problem, except for
`validate -datastore` and `propose`, which create it.

- `sealedids validate [-datastore file.json]` checks the set files,
  `ignore.yaml` and `review.yaml`, and with a datastore first syncs the
  files to it: it adds new products, rewrites the names, moves a product
  whose set changed, and gives a created product the `tcgplayerProductId`
  the datastore lists under its set and name. It reports the products the
  datastore no longer lists (kept as they are), the created products whose
  set the datastore has no product of, and the datastore's products with no
  TCGplayer id that the files lack. It always rewrites the order and the
  file names, and saves nothing if it finds a problem, a datastore that
  lists no sealed products among them. A datastore entry may give its
  TCGplayer id as `externalLinks.tcgPlayerId`, as
  `identifiers.tcgplayerProductId`, or as both when they agree; one where
  they disagree is a problem.
- `sealedids build` writes `outputs/<game>.json` from the set files: set
  code, then product name, then the product's `identifiers` as the set file
  holds them, sets and names sorted, and only products that hold a store
  id. A game with nothing is `{}`. Every id is in it, proposed or confirmed,
  so a proposed id is published like a confirmed one; only the `proposed`
  field itself is left out. For `-game magic` it reads MTGJSON's
  `AllPrintings.json` (the `-datastore` file) and finds each product by set
  and name; the output is keyed by MTGJSON's uuid, `{"<uuid>": {"<idName>":
  "<id>"}}`, holding only the ids the files give. It leaves out a product
  MTGJSON does not list, and an id MTGJSON has on another product, names each
  on stderr and exits 4. On stdout it
  prints a `redundant:` line for each id MTGJSON already has and a
  `conflict:` line for each one it has differently; both are still written,
  and go-mtgban decides at load. A product MTGJSON does not list whose ids are
  all proposed is left out with a `gone:` line, and a `warning:` line on
  stderr counts them; `sync` shows it on the run's page.

  ```json
  {
    "ROF": {
      "Rise of the Floodborn Booster Box": {"tcgplayerProductId": "543210", "mcmId": "731234", "csiId": "390123"},
      "Rise of the Floodborn Booster Box (Japanese)": {"mcmId": "799999"}
    }
  }
  ```

  Last comes the `ignored` section, the entries of `ignore.yaml` by id name,
  each id with its entry's name. go-mtgban's sealed scrapers
  skip these; datastore-gen passes over them. The reasons stay in
  `ignore.yaml`:

  ```json
  {
    "ignored": {
      "mcmId": {
        "731235": "Rise of the Floodborn Playmat"
      }
    }
  }
  ```

- `sealedids propose -datastore file.json -prices <dir>` syncs the files to
  the datastore as `validate -datastore` does, then adds the store ids found
  in the price files. `-prices` holds the game's part of the `mtgban-dumps`
  bucket, decompressed: `<scraper>/retail/*.json` and
  `<scraper>/buylist/*.json`. See "Proposing" below.
- `sealedids associate [-store mcmId] [-datastore file.json]` walks
  `review.yaml` and lets a person settle each entry at the keyboard.
  `-store` names the one store to walk (by default every store). See
  "Associating by hand" below.
- `sealedids games` lists the games, one a line. The workflows loop over it, so
  a new game is added in `datastore.Games` alone.

Running `validate`, `build` or `propose` twice on the same input changes
nothing the second time.

## Proposing

The scrapers already decide which product each store listing is, and publish
the answer: a price file lists every product by its datastore id, with the
store's own id on each price. `propose` reads those files for each store of
`stores.yaml` and writes the ids the files here lack. It asks no store and
needs no store credential.

A priced product reaches a product of the files by its TCGplayer id, or, for
a Magic product and one created here that the datastore publishes, by its set
and name. A price on a product the datastore or the files do not have is left out.

What it does with each id:

- An id already on a product, or in `ignore.yaml`, is left as it is.
- A new id priced as exactly one product, which holds no id of the store and
  has no other new id, is written there, with the store added to `proposed`.
  It is in `build`'s output at once, so it is published that day.
- These go to `review.yaml`, with the reason: an id priced as a product that
  already holds another id of the store, two or more new ids priced as one
  product, and one id priced as more than one product.
- A held id stays in `review.yaml` until a person settles it. Entries no
  price mentions stay too.

For every store with prices it prints one line: how many ids it proposed, how
many were already known, how many are new in review, and how many it could not
place: priced as a product the datastore or the files do not have, or an id
the files cannot hold. A last line lists the stores with no prices. Four
things print a `warning:` line and pass, as nothing in the files depends on a
price being there; `sync` shows them on the run's page:

- a store has no prices, though products hold ids of it;
- a store's prices mention under a quarter of its ids on products, once it
  has 20, so the scrape likely came back short;
- a store still prices an id that is in `ignore.yaml`. Its price is older than
  the entry, or its scraper does not read the ignored ids;
- an id in `ignore.yaml` has exactly the name of a product that holds no id of
  the store, as when TCGplayer has come to list it. The log names each one:
  where it is the product, take the entry out of `ignore.yaml` so that the id
  is proposed; where it is not, give the entry the store's own name.

A store whose file cannot be read is named with the error and changes nothing; the others are
still saved, and the command exits 1.

So an id appears once its product is priced, and `propose` never removes or
moves one. The scrapers match by the published id, so a wrong one keeps being
priced on the wrong product until a person corrects it: move the id to the
right product, or to `ignore.yaml` with a reason. The scrapers skip
an ignored id without a word or a price, in every game.

To settle a `review.yaml` entry, run `associate` (below), or do by hand
what it does: put the id on the right product in the set file (under the
store's name, without adding the store to `proposed`), or in `ignore.yaml`
with a reason, then delete the entry from `review.yaml`. Deleting a held
entry is what clears its hold. `validate` refuses an id left in
`review.yaml` that is also on a product or in `ignore.yaml`.

## Associating by hand

Run `sealedids associate -game <game>` after a `propose` run leaves entries
in `review.yaml`, to settle them at the keyboard rather than by editing the
files. Add `-store mcmId` to walk one store's entries only. Held entries are
walked too: settling one is how a person clears its hold.

For each entry it prints the store, the id, its name, the reason and `held`
when it is held (text cleaned, so a name cannot reach the terminal as a
control sequence), then the five products of the
files whose names are closest to the entry's name, numbered 0 to 4, each
with the id it already holds of that store, if any. Closeness compares the
lowercased words of the two names, sorted, so word order does not count.
Then it reads one line:

- empty or `0` to `4`: pick that product. The id becomes its confirmed id
  for the store, and nothing else on the product changes. If the product
  already holds an id of the store, it asks `replace <old id>? [y/N]`; only
  `y` replaces it, and the old id then goes to `review.yaml` with the reason
  "replaced by hand", held, so `propose` never puts it back. This is the
  one place a confirmed id is replaced.
- a product's exact name: pick it, when only one set has a product of that
  name.
- `m`, `b`: the next or previous five products.
- `i`: ignore it. It asks for a reason (`not ours` if left empty) and adds
  the entry to `ignore.yaml`. An entry named as one of our products, as
  `propose` names them, is written as `filed under <product>`.
- `c`: create a product for it (not for Magic). It asks for the set code, then the name,
  offering the entry's name. A set with no file yet is made only after
  `no <code>.yaml yet, create a new set? [y/N]`; with `-datastore` a set
  code the datastore has no sealed product in is refused (the datastore is
  read only for its set codes: nothing is synced). The name offered is
  cleaned and trimmed. Typographic quotes in
  the name are made plain, as datastore-gen does when it publishes names. A
  name the set already has is refused, and so is one `validate` would
  refuse, and one whose slug is empty, all digits, or another created
  product's of the set. The product holds this one id, confirmed.
- `s`: skip it, leaving it in `review.yaml`.
- `q`, or the end of the input: stop.
- `h`, or anything else: list the keys.

Every pick, ignore and create takes the entry out of `review.yaml`, checks
the files as `validate` does, and saves the whole game at once, so stopping
at any point loses nothing already settled. A change that check refuses is
undone and the entry asked again. At the end it prints how many entries it
settled and how many are left in review. When nothing is in review (for the
store asked) it says so and changes nothing.

## Created products

A created product is one made here for a store product TCGplayer does not
list: it has no `tcgplayerProductId`, only store ids. `associate`'s `c` key
makes one; adding it to the set file by hand works too. It is in `build`'s
output, and so in the uploaded file, at once, but it reaches a datastore
only once datastore-gen publishes products from this list, minting the
product's id from its set and name. Until then no scraper can price it.

When the datastore later lists a TCGplayer product of the same set under
exactly the created product's name, `validate -datastore` and `propose`
give the created product that `tcgplayerProductId` and keep its store ids.

When it lists it under another spelling, both products stay, and a person
merges them in the set file: move each store id of the created product
onto the TCGplayer product, leaving the store out of that product's
`proposed`; where the TCGplayer product already holds an id of that store,
keep the right one and put the other in `ignore.yaml` with a reason. Then
delete the created product, run `validate`, and commit. The
created product's own id is no longer published.

## Automation

On every pull request CI runs the Go gates, then `validate` and `build` for
every other game and fails if `build` refuses the files, or if that changes one or writes a new one
under `data/`: an unsorted set file does not merge.
Magic gets only its `validate` line: its `build` needs MTGJSON's
`AllPrintings.json`, which CI does not download, so its output is built by the
`sync` workflow instead. It reads no datastore and no secret.

The `sync` workflow is scheduled every day for 16:17 UTC, a few hours after the
datastores are published (GitHub often starts it hours late), for every game, in this repository
only (a fork's schedule does nothing). It can also be run by hand from `master`
(Actions, `sync`, optionally one game); run from any other branch it fails at
once. For each game it downloads the published datastore and the sealed price
files, runs `propose` and `build`, and a final job makes one commit to `master`, `data: propose store
ids`, holding what changed, and pushes. After the push it compresses each
game's `outputs/<game>.json` and uploads it to the B2 bucket
`mtgban-datastore` as `<game>/sealed/sealed-ids.json.xz`, every day, changed or not,
so each game's file is always there, `{}` for a game with nothing. Every id
in the files goes into it, proposed or confirmed, so an id `propose` wrote
that day is published that day. The output files are never committed: to read one,
run `build`.
Nothing uploads on a push: a change pushed by hand (after `associate`, for
example) reaches the bucket on the next daily run, or at once by running
`sync` by hand.

Magic's datastore is not in the bucket: it is `AllPrintings.json`, from the
repository variable `DATASTORE_MAGIC` if one is set, or else from
`https://mtgjson.com/api/v5/AllPrintings.json.xz`.

It needs four repository secrets:

- `B2_APPLICATION_KEY_ID_DATASTORE` and `B2_APPLICATION_KEY_DATASTORE`, a B2
  key that reads the datastores in `mtgban-datastore` and writes each
  game's `sealed/` folder there.
- `B2_APPLICATION_KEY_ID_DUMPS` and `B2_APPLICATION_KEY_DUMPS`, the key that
  reads the price files in `mtgban-dumps`.

A red run means at least one game needs a look; its job's log names the
step that failed. If a store's price file could not be read, the game's other stores were still
saved, committed and uploaded. So was everything else in Magic's files when
`build` left out ids a person has to move. If `propose` could not read the game's files
or its datastore, it saved nothing, and the game's committed and uploaded
files stayed as they were. If a download or the build failed, `propose` was
given a bad flag or could not save its files, or the game's job ran past its
30 minutes, that game kept its files and its
uploaded file from before, and the other games went ahead. If the push was
refused, nothing was uploaded. If one game's upload failed, the others were
still uploaded.

The commit is pushed with the workflow's own token, so CI does not run on it,
and a protected `master` must let the Actions bot push. A run works on the
commit at `master`'s head when it starts, and it pushes even when it has nothing to commit: if
`master` moved meanwhile the push is refused, nothing is uploaded and nothing
is lost, so an older tree never reaches the bucket. GitHub's "Re-run failed
jobs" reuses the same commit and artifacts and is refused again once
`master` has moved, so dispatch a new `sync` run instead. Two runs never
overlap: one triggered while another is running waits for it, then takes
`master` as that one left it. GitHub
keeps only the newest waiting run, cancelling an older one still waiting.
