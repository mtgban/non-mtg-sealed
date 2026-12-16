// Package stores names the stores whose sealed catalogs propose ids, the
// games each one carries, and how to ask each one's matching.
package stores

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/mtgban/go-mtgban/cardmarket"
	"github.com/mtgban/go-mtgban/cardtrader"
	"github.com/mtgban/go-mtgban/coolstuffinc"
	"github.com/mtgban/go-mtgban/matcher"
	// Registers every game's datastore loader with matcher.Open.
	_ "github.com/mtgban/go-mtgban/matcher/games"
	"github.com/mtgban/go-mtgban/miniaturemarket"
	"github.com/mtgban/go-mtgban/mtgban"
	"github.com/mtgban/go-mtgban/starcitygames"

	"github.com/mtgban/non-mtg-sealed/internal/idfile"
	"github.com/mtgban/non-mtg-sealed/internal/propose"
)

// Store is one store's sealed catalog matching.
type Store struct {
	IDName string   // one of idfile.Stores
	Games  []string // the games the store carries sealed products for
	// Complete is true when Match pulls the store's whole catalog, so a
	// short pull is a failure; a store searched in parts is not complete.
	Complete bool
	// Match asks the store's matching about its whole sealed catalog for
	// b's game, reading any credential through env.
	Match func(ctx context.Context, b *matcher.Backend, env func(string) string) ([]mtgban.SealedMatch, error)
}

// The variables holding the stores' credentials.
const (
	cardTraderTokenVar = "CARDTRADER_TOKEN_BEARER"
	scgAPIKeyVar       = "SCG_API_KEY"
)

// All lists every store asked daily, in idfile.Stores order. A name of
// idfile.Stores missing here has its ids kept by hand.
var All = []Store{
	{
		IDName:   "mcmId",
		Games:    []string{"lorcana", "riftbound", "onepiece", "pokemon", "yugioh", "fleshandblood", "gundam"},
		Complete: true,
		Match:    matchCardmarket,
	},
	{
		IDName:   "cardtraderId",
		Games:    []string{"lorcana", "riftbound", "onepiece", "pokemon", "yugioh", "fleshandblood", "gundam"},
		Complete: true,
		Match: func(ctx context.Context, b *matcher.Backend, env func(string) string) ([]mtgban.SealedMatch, error) {
			token, err := credential(env, cardTraderTokenVar)
			if err != nil {
				return nil, err
			}
			return cardtrader.MatchSealedCatalog(ctx, b, token)
		},
	},
	{
		IDName: "csiId",
		Games:  []string{"lorcana", "riftbound", "onepiece", "pokemon", "yugioh"},
		Match: func(ctx context.Context, b *matcher.Backend, _ func(string) string) ([]mtgban.SealedMatch, error) {
			return coolstuffinc.MatchSealedCatalog(ctx, b)
		},
	},
	{
		IDName:   "scgId",
		Games:    []string{"lorcana", "riftbound", "fleshandblood"},
		Complete: true,
		Match: func(ctx context.Context, b *matcher.Backend, env func(string) string) ([]mtgban.SealedMatch, error) {
			key, err := credential(env, scgAPIKeyVar)
			if err != nil {
				return nil, err
			}
			return starcitygames.MatchSealedCatalog(ctx, b, key)
		},
	},
	{
		IDName: "miniaturemarketId",
		Games:  []string{"lorcana", "riftbound", "onepiece", "fleshandblood", "gundam"},
		Match: func(ctx context.Context, b *matcher.Backend, _ func(string) string) ([]mtgban.SealedMatch, error) {
			return miniaturemarket.MatchSealedCatalog(ctx, b)
		},
	},
}

// matchCardmarket builds the CardTrader bridge Cardmarket places products
// through; without it Cardmarket's answers for the day are not complete.
func matchCardmarket(ctx context.Context, b *matcher.Backend, env func(string) string) ([]mtgban.SealedMatch, error) {
	token, err := credential(env, cardTraderTokenVar)
	if err != nil {
		return nil, err
	}
	bridge, err := cardtrader.SealedBridge(ctx, token, b.Game)
	if err != nil {
		return nil, fmt.Errorf("building the CardTrader bridge: %w", err)
	}
	return cardmarket.MatchSealedCatalog(ctx, b, bridge)
}

func credential(env func(string) string, name string) (string, error) {
	v := env(name)
	if v == "" {
		return "", fmt.Errorf("%s is not set", name)
	}
	return v, nil
}

// Answers turns matches into propose.Answers by reading each uuid's
// product off the backend: its TCGplayer id, set and name.
func Answers(b *matcher.Backend, matches []mtgban.SealedMatch) []propose.Answer {
	out := make([]propose.Answer, len(matches))
	for i, m := range matches {
		out[i].SealedMatch = m
		if m.UUID == "" {
			continue
		}
		co, err := b.GetUUID(m.UUID)
		if err != nil {
			continue
		}
		out[i].ProductSet = co.SetCode
		out[i].ProductName = co.Name
		if id := co.Identifiers[idfile.TCGplayerID]; id != "" {
			// An id the files could not hold stays as it is and matches nothing.
			if n, err := idfile.NormIdentifier(string(b.Game), idfile.TCGplayerID, id); err == nil {
				id = n
			}
			out[i].TCGplayerID = id
		}
	}
	return out
}

// frame is one open object or array while copying.
type frame struct {
	object bool
	ids    bool // an object that is the value of an identifiers key
	key    bool // an object whose next token is a key
	n      int  // members or elements written
}

// WithoutStoreIDs copies a datastore document, dropping every key of
// idfile.Stores from every identifiers object it holds, at any depth.
// It streams token by token and writes numbers exactly as read.
func WithoutStoreIDs(r io.Reader, w io.Writer) error {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	bw := &sink{Writer: bufio.NewWriter(w)}
	var stack []frame
	idsNext := false // the next value is an identifiers value
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return fmt.Errorf("reading the datastore: %w", err)
		}
		var top *frame
		if len(stack) > 0 {
			top = &stack[len(stack)-1]
		}
		done := false
		switch {
		case top != nil && top.object && top.key:
			if tok == json.Delim('}') {
				bw.byte('}')
				stack = stack[:len(stack)-1]
				done = len(stack) == 0
				valueDone(stack)
				break
			}
			key, ok := tok.(string)
			if !ok {
				return fmt.Errorf("reading the datastore: %v where a key belongs", tok)
			}
			if top.ids && slices.Contains(idfile.Stores, key) {
				if err := skipValue(dec); err != nil {
					return fmt.Errorf("reading the datastore: %w", err)
				}
				break
			}
			if top.n > 0 {
				bw.byte(',')
			}
			top.n++
			top.key = false
			writeString(bw, key)
			bw.byte(':')
			idsNext = key == "identifiers"
		case top != nil && !top.object && tok == json.Delim(']'):
			bw.byte(']')
			stack = stack[:len(stack)-1]
			done = len(stack) == 0
			valueDone(stack)
		default:
			if top != nil && !top.object {
				if top.n > 0 {
					bw.byte(',')
				}
				top.n++
			}
			switch v := tok.(type) {
			case json.Delim:
				bw.byte(byte(v))
				stack = append(stack, frame{object: v == '{', ids: v == '{' && idsNext, key: true})
			case string:
				writeString(bw, v)
			case json.Number:
				bw.str(string(v))
			case bool:
				bw.str(strconv.FormatBool(v))
			case nil:
				bw.str("null")
			}
			idsNext = false
			if _, open := tok.(json.Delim); !open {
				done = len(stack) == 0
				valueDone(stack)
			}
		}
		// A reader that stopped reading ends the copy here, not at EOF.
		if bw.err != nil {
			return fmt.Errorf("writing the copy: %w", bw.err)
		}
		if done {
			return bw.Flush()
		}
	}
}

// valueDone marks the end of a member's value in the innermost object.
func valueDone(stack []frame) {
	if len(stack) > 0 && stack[len(stack)-1].object {
		stack[len(stack)-1].key = true
	}
}

// skipValue reads one whole value off dec.
func skipValue(dec *json.Decoder) error {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
			} else {
				depth--
			}
		}
		if depth == 0 {
			return nil
		}
	}
}

// sink is a buffered writer that keeps its first error.
type sink struct {
	*bufio.Writer
	err error
}

func (s *sink) byte(c byte) {
	if s.err == nil {
		s.err = s.WriteByte(c)
	}
}

func (s *sink) str(v string) {
	if s.err == nil {
		_, s.err = s.WriteString(v)
	}
}

const hexDigits = "0123456789abcdef"

// writeString writes s as a JSON string, escaping only what JSON requires.
func writeString(bw *sink, s string) {
	bw.byte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		bw.str(s[start:i])
		switch c {
		case '"', '\\':
			bw.byte('\\')
			bw.byte(c)
		case '\n':
			bw.str(`\n`)
		case '\r':
			bw.str(`\r`)
		case '\t':
			bw.str(`\t`)
		default:
			bw.str(`\u00`)
			bw.byte(hexDigits[c>>4])
			bw.byte(hexDigits[c&0xf])
		}
		start = i + 1
	}
	bw.str(s[start:])
	bw.byte('"')
}
