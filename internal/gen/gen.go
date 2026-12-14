// Package gen produces short ids (IdGeneratorFastShort) and mnemonics
// (Generator) exactly like the Java vrtlr.
package gen

import (
	"bufio"
	"io/fs"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
)

// Alphabet is '0'-'9', 'A'-'Z', 'a'-'z', '_', '-' (64 characters).
const Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_-"

// ID returns a 6 character id: from each of two random 32-bit ints the
// characters at bits 0-5, 6-11 and 12-17.
func ID() string {
	b := make([]byte, 0, 6)
	for range 2 {
		l := rand.Uint32()
		b = append(b, Alphabet[l&63], Alphabet[(l>>6)&63], Alphabet[(l>>12)&63])
	}
	return string(b)
}

// Mnemonic generates "zero_first_second" word triples.
type Mnemonic struct {
	zero, first, third []string
}

// NewMnemonic loads the word lists words/zero, words/first and words/second.
//
// The Java Generator had a copy/paste bug and loaded its third list from
// words/first again, so words/second was never used. This version uses the
// intended list (an intentional difference; mnemonics are display-only).
func NewMnemonic(words fs.FS) (*Mnemonic, error) {
	z, err := readSet(words, "zero")
	if err != nil {
		return nil, err
	}
	f, err := readSet(words, "first")
	if err != nil {
		return nil, err
	}
	t, err := readSet(words, "second")
	if err != nil {
		return nil, err
	}
	return &Mnemonic{z, f, t}, nil
}

// readSet mirrors BufferedReader.readLine into a TreeSet.
func readSet(fsys fs.FS, name string) ([]string, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	set := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		set[strings.TrimSuffix(sc.Text(), "\r")] = true
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

// pick reproduces (int)Math.round(Math.random()*(n-1)): the first and last
// index are half as likely as the others.
func pick(n int) int {
	if n <= 1 {
		return 0
	}
	return int(math.Floor(rand.Float64()*float64(n-1) + 0.5))
}

// Generate returns a new mnemonic.
func (m *Mnemonic) Generate() string {
	return m.zero[pick(len(m.zero))] + "_" + m.first[pick(len(m.first))] + "_" + m.third[pick(len(m.third))]
}

// Sizes returns the list lengths (for logging and tests).
func (m *Mnemonic) Sizes() (int, int, int) { return len(m.zero), len(m.first), len(m.third) }
