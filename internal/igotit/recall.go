package igotit

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

var promptStopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "for": true, "from": true, "how": true, "in": true,
	"is": true, "it": true, "of": true, "on": true, "or": true, "that": true,
	"the": true, "this": true, "to": true, "was": true, "what": true, "when": true,
	"where": true, "which": true, "why": true, "with": true, "not": true, "who": true,
	"please": true, "thanks": true, "thank": true, "yes": true, "yeah": true, "yep": true,
	"sure": true, "okay": true, "can": true, "could": true, "would": true, "should": true,
	"will": true, "want": true, "need": true, "let": true, "lets": true, "just": true,
	"also": true, "make": true, "get": true, "got": true, "use": true, "using": true,
	"add": true, "fix": true, "check": true, "run": true, "look": true, "looks": true,
	"see": true, "tell": true, "help": true, "think": true, "know": true, "right": true,
	"now": true, "here": true, "there": true, "some": true, "more": true, "like": true,
	"about": true, "into": true, "work": true, "working": true, "change": true, "changes": true,
	"update": true, "file": true, "files": true, "code": true, "test": true, "tests": true,
	"commit": true, "push": true, "build": true, "error": true, "errors": true, "issue": true,
	"issues": true, "problem": true, "feature": true, "project": true, "thing": true, "things": true,
	"way": true, "time": true, "back": true, "again": true, "next": true, "first": true,
	"last": true, "new": true, "old": true, "good": true, "better": true, "best": true,
	"same": true, "other": true, "all": true, "any": true, "every": true, "each": true,
	"much": true, "many": true, "very": true, "well": true, "still": true, "even": true,
	"only": true, "before": true, "after": true, "while": true, "then": true, "than": true,
	"because": true, "since": true, "until": true, "without": true, "instead": true, "rather": true,
	"already": true, "never": true, "always": true, "dont": true, "cant": true, "wont": true,
	"isnt": true, "arent": true, "youre": true, "weve": true, "something": true, "anything": true,
	"everything": true, "nothing": true, "actually": true, "really": true, "maybe": true,
	"does": true, "did": true, "doing": true, "done": true, "have": true, "has": true,
	"had": true, "been": true, "being": true, "they": true, "them": true, "their": true,
	"these": true, "those": true, "ahead": true, "discuss": true, "revisit": true, "tweak": true,
	"git": true, "status": true, "diff": true, "branch": true, "repo": true,
	"you": true, "your": true, "yours": true, "our": true, "ours": true,
	"she": true, "her": true, "him": true, "his": true, "its": true, "myself": true,
	"wanting": true, "trying": true, "going": true, "gonna": true, "give": true, "take": true,
	"put": true, "keep": true, "move": true, "show": true, "list": true, "read": true,
	"write": true, "edit": true, "save": true, "saving": true, "open": true, "close": true,
}

var shortDomainTerms = map[string]bool{
	"ui": true, "ux": true, "db": true, "id": true, "js": true, "ts": true,
	"go": true, "qa": true, "ci": true, "cd": true, "2fa": true, "pr": true, "mr": true,
}

const maxPromptTerms = 16

func tokenizeText(s string) []string {
	raw := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_'
	})
	return raw
}

func extractPromptTerms(prompt string) []string {
	seen := map[string]bool{}
	terms := []string{}
	for _, tok := range tokenizeText(prompt) {
		if promptStopwords[tok] || seen[tok] {
			continue
		}
		if len([]rune(tok)) < 3 && !shortDomainTerms[tok] {
			continue
		}
		seen[tok] = true
		terms = append(terms, tok)
		if len(terms) >= maxPromptTerms {
			break
		}
	}
	return terms
}

func termMatchesToken(qTerm, docTok string) bool {
	if qTerm == docTok {
		return true
	}
	if len([]rune(qTerm)) >= 4 && len([]rune(docTok)) >= 4 {
		// Light stem/prefix tolerance for plurals and derivations like
		// notification/notifications, embed/embeddable, permission/permissions.
		return strings.HasPrefix(docTok, qTerm) || strings.HasPrefix(qTerm, docTok)
	}
	return false
}

func nodeHeaderAndFullTokens(n *Node) (header, full []string) {
	var hb strings.Builder
	hb.WriteString(n.ID)
	hb.WriteByte(' ')
	hb.WriteString(n.Title)
	if len(n.Tags) > 0 {
		hb.WriteByte(' ')
		hb.WriteString(strings.Join(n.Tags, " "))
	}
	if raw, ok := n.Meta["aliases"].([]any); ok {
		for _, v := range raw {
			if s, ok := v.(string); ok {
				hb.WriteByte(' ')
				hb.WriteString(s)
			}
		}
	}
	if scopes := nodeScopes(n); len(scopes) > 0 {
		hb.WriteByte(' ')
		hb.WriteString(strings.Join(scopes, " "))
	}
	headerText := hb.String()
	header = tokenizeText(headerText)

	var fb strings.Builder
	fb.WriteString(headerText)
	if n.Body != "" {
		fb.WriteByte(' ')
		fb.WriteString(n.Body)
	}
	for _, key := range []string{"is", "not", "reason"} {
		if s := metaString(n, key); s != "" {
			fb.WriteByte(' ')
			fb.WriteString(s)
		}
	}
	full = tokenizeText(fb.String())
	return header, full
}

func tokensContainTerm(tokens []string, term string) bool {
	for _, tok := range tokens {
		if termMatchesToken(term, tok) {
			return true
		}
	}
	return false
}

func (s *Store) promptRecall(prompt string, maxResults int) ([]Item, error) {
	if maxResults <= 0 {
		maxResults = 3
	}
	terms := extractPromptTerms(prompt)
	if len(terms) == 0 {
		return nil, nil
	}
	if err := s.ensureCache(); err != nil {
		return nil, err
	}

	// Build FTS5 OR prefix query for candidate generation.
	ftsParts := make([]string, 0, len(terms))
	for _, t := range terms {
		quoted := `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		if len([]rune(t)) >= 3 {
			quoted += "*"
		}
		ftsParts = append(ftsParts, quoted)
	}
	ftsQ := strings.Join(ftsParts, " OR ")

	rows, err := s.DB.Query(`
		SELECT n.id, bm25(search_fts, 0.0, 0.0, 5.0, 1.5, 3.0) AS score
		FROM nodes n
		JOIN search_fts ON search_fts.node_id = n.id
		WHERE search_fts MATCH ?
		  AND n.kind IN ('decision','knowledge','contract')
		  AND n.status NOT IN ('archived','superseded','done','wontfix')
		ORDER BY score, n.id
		LIMIT 30
	`, ftsQ)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type ftsCand struct {
		id   string
		bm25 float64
	}
	cands := []ftsCand{}
	for rows.Next() {
		var c ftsCand
		if err := rows.Scan(&c.id, &c.bm25); err != nil {
			return nil, err
		}
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return nil, nil
	}

	// Compute document frequencies over live decision/knowledge/contract nodes
	// so rare domain terms dominate over ubiquitous workspace vocabulary.
	df := make(map[string]int, len(terms))
	totalDocs := 0
	for _, n := range s.Graph.Nodes {
		if !live(n) || (n.Kind != "decision" && n.Kind != "knowledge" && n.Kind != "contract") {
			continue
		}
		totalDocs++
		_, fullToks := nodeHeaderAndFullTokens(n)
		for _, t := range terms {
			if tokensContainTerm(fullToks, t) {
				df[t]++
			}
		}
	}
	if totalDocs == 0 {
		return nil, nil
	}

	rareCutoff := max(totalDocs/8, 3)
	if rareCutoff > 5 {
		rareCutoff = 5
	}
	nonUbiquitousCutoff := max(totalDocs/3, 12)
	singleTermCutoff := max(totalDocs/6, 8)

	type scored struct {
		id    string
		score float64
	}
	kept := []scored{}
	for _, c := range cands {
		n := s.Graph.Nodes[c.id]
		if n == nil || !live(n) {
			continue
		}
		headerToks, fullToks := nodeHeaderAndFullTokens(n)
		headerHits := 0
		totalHits := 0
		rareHeaderHit := false
		hasNonUbiquitous := false
		idfSum := 0.0

		for _, t := range terms {
			docFreq := df[t]
			idf := math.Log(float64(totalDocs+1)/float64(docFreq+1)) + 1.0
			inHeader := tokensContainTerm(headerToks, t)
			inFull := inHeader || tokensContainTerm(fullToks, t)
			if inFull {
				totalHits++
				idfSum += idf
				if docFreq <= nonUbiquitousCutoff {
					hasNonUbiquitous = true
				}
			}
			if inHeader {
				headerHits++
				if docFreq <= rareCutoff {
					rareHeaderHit = true
				}
			}
		}

		pass := false
		if len(terms) >= 2 {
			pass = (totalHits >= 2 && hasNonUbiquitous) || (headerHits >= 1 && rareHeaderHit)
		} else {
			pass = headerHits >= 1 && df[terms[0]] <= singleTermCutoff
		}
		if !pass {
			continue
		}

		composite := float64(headerHits)*3.0 + idfSum*2.0 + (-c.bm25)*0.25
		kept = append(kept, scored{id: c.id, score: composite})
	}

	if len(kept) == 0 {
		return nil, nil
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].score != kept[j].score {
			return kept[i].score > kept[j].score
		}
		return kept[i].id < kept[j].id
	})
	if len(kept) > maxResults {
		kept = kept[:maxResults]
	}

	idx := s.Graph.index()
	items := make([]Item, 0, len(kept))
	for _, k := range kept {
		if n := s.Graph.Nodes[k.id]; n != nil {
			items = append(items, Item{Category: "recalled", ID: n.ID, Text: nodeText(idx, n)})
		}
	}
	return items, nil
}
