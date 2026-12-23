package usccb

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSolveChallengeFindsProof(t *testing.T) {
	page := []byte(`<title>Checking connection</title>` +
		`<script>var PROOF_COOKIE_NAME = 'X_Obolus_Proof';` +
		`const CONFIG = { nonce: 'abcd1234', challengeToken: 'deadbeef', ` +
		`challengeTimestamp: '1700000000', difficulty: '8', mode: 'aggressive' };</script>`)

	proof, err := solveChallenge(page)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(proof, ":")
	if len(parts) != 5 {
		t.Fatalf("proof = %q, want 5 parts", proof)
	}
	if parts[0] != "1700000000" || parts[1] != "abcd1234" || parts[2] != "deadbeef" {
		t.Errorf("proof fields = %v", parts)
	}
	nonce, err := strconv.ParseUint(parts[4], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("abcd1234:mine:" + strconv.FormatUint(nonce, 10)))
	if got := leadingZeroBits(sum[:]); got < 8 {
		t.Errorf("hash has %d leading zero bits, want at least 8", got)
	}
}

func TestSolveChallengeRejectsIncompletePage(t *testing.T) {
	if _, err := solveChallenge([]byte(`<p>Checking connection</p>`)); err == nil {
		t.Fatal("expected an error for a page without challenge fields")
	}
}

func TestFetchPageSolvesConnectionCheck(t *testing.T) {
	const key = "2026-12-25"
	const dayPage = `<div class="wr-block b-lectionary"><h2>Christmas</h2>` +
		`<header class="content-header"><h3 class="name">Gospel</h3>` +
		`<p class="address"><a href="#">John 1:1-18</a></p></header>` +
		`<p>In the beginning was the Word.</p></div>`

	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		cookie, err := r.Cookie("X_Obolus_Proof")
		if err != nil || cookie.Value == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `<title>Checking connection</title><script>`+
				`var PROOF_COOKIE_NAME = 'X_Obolus_Proof';`+
				`const CONFIG = { nonce: 'abcd1234', challengeToken: 'deadbeef', `+
				`challengeTimestamp: '1700000000', difficulty: '8', mode: 'aggressive' };</script>`)
			return
		}
		parts := strings.Split(cookie.Value, ":")
		if len(parts) != 5 || parts[1] != "abcd1234" || parts[2] != "deadbeef" {
			t.Errorf("unexpected proof cookie %q", cookie.Value)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		nonce, err := strconv.ParseUint(parts[4], 10, 64)
		if err != nil {
			t.Errorf("bad mining nonce in %q", cookie.Value)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		sum := sha256.Sum256([]byte("abcd1234:mine:" + strconv.FormatUint(nonce, 10)))
		if leadingZeroBits(sum[:]) < 8 {
			t.Errorf("proof does not meet difficulty: %q", cookie.Value)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, dayPage)
	}))
	defer server.Close()

	// Drop any cached proof from another test so the challenge is exercised.
	obolusProof.Lock()
	obolusProof.cookie = ""
	obolusProof.expires = time.Time{}
	obolusProof.Unlock()

	day, err := FetchPage(context.Background(), server.URL+"/bible/readings/122526.cfm", key)
	if err != nil {
		t.Fatal(err)
	}
	if day.Title != "Christmas" || len(day.Sections) != 1 {
		t.Fatalf("unexpected day: %+v", day)
	}
	if requests != 2 {
		t.Errorf("requests = %d, want 2 (challenge then page)", requests)
	}
}
