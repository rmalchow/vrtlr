package gen

import (
	"regexp"
	"strings"
	"testing"

	"vrtlr/internal/assets"
)

func TestID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-Za-z_-]{6}$`)
	seen := map[byte]bool{}
	for range 5000 {
		id := ID()
		if !re.MatchString(id) {
			t.Fatalf("bad id %q", id)
		}
		for i := range id {
			seen[id[i]] = true
		}
	}
	if len(seen) != 64 || len(Alphabet) != 64 {
		t.Errorf("alphabet coverage %d", len(seen))
	}
}

func TestMnemonic(t *testing.T) {
	m, err := NewMnemonic(assets.Words)
	if err != nil {
		t.Fatal(err)
	}
	z, f, s := m.Sizes()
	if z == 0 || f == 0 || s == 0 || f == s {
		t.Fatalf("sizes %d %d %d", z, f, s)
	}
	inZero, inFirst, inSecond := set(m.zero), set(m.first), set(m.third)
	for range 1000 {
		p := strings.Split(m.Generate(), "_")
		if len(p) != 3 || !inZero[p[0]] || !inFirst[p[1]] || !inSecond[p[2]] {
			t.Fatalf("bad mnemonic %v", p)
		}
	}
	for i := 1; i < len(m.first); i++ {
		if m.first[i-1] >= m.first[i] {
			t.Fatal("list not sorted/deduplicated")
		}
	}
}

func set(l []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range l {
		m[s] = true
	}
	return m
}

// Math.round(random*(n-1)): ends are half as likely as inner indices.
func TestPickDistribution(t *testing.T) {
	const n, draws = 5, 400000
	var c [n]int
	for range draws {
		c[pick(n)]++
	}
	// expected: 1/8, 1/4, 1/4, 1/4, 1/8
	for i, want := range []float64{0.125, 0.25, 0.25, 0.25, 0.125} {
		got := float64(c[i]) / draws
		if got < want-0.01 || got > want+0.01 {
			t.Errorf("index %d: %.3f want %.3f", i, got, want)
		}
	}
	if pick(1) != 0 {
		t.Error("pick(1)")
	}
}
