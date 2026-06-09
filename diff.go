// diff.go: word-level diff for the review window's "what changed?" coloring.
//
// diffOriginal compares the ORIGINAL text against the PROPOSED text and
// splits the original into segments, marking the words the proposal changed
// or removed. The review window renders those segments in dark red so what's
// about to change is visible at a glance.
//
// The algorithm is the classic longest-common-subsequence (LCS), computed
// over WORDS rather than characters: any original word that is part of the
// longest in-order run of words shared with the proposal counts as
// "unchanged"; every other word was edited or deleted. Word-level because
// "1st," → "First," reads better as one red word than as three red letters
// scattered inside a black one.
package main

import "unicode"

// diffSegment is a run of the original text plus whether the proposal
// changed/removed it. Concatenating a diff's segment texts reproduces the
// original exactly — the diff only ever decides color, never content.
type diffSegment struct {
	text    string
	changed bool
}

// maxDiffWords caps the LCS table, which is O(words² ) in time and memory.
// Selections are normally well under a thousand words; past the cap we skip
// coloring (one plain segment) rather than stall the GUI thread.
const maxDiffWords = 2000

// isSpaceToken reports whether a splitWords token is a whitespace run.
// Tokens are homogeneous, so checking the first rune is enough.
func isSpaceToken(t string) bool {
	for _, r := range t {
		return unicode.IsSpace(r)
	}
	return false
}

// splitWords splits s into alternating word and whitespace tokens, preserving
// every byte: concatenating the tokens reproduces s exactly.
func splitWords(s string) []string {
	var tokens []string
	start := 0
	inSpace := false
	for i, r := range s {
		isSpace := unicode.IsSpace(r)
		if i == 0 {
			inSpace = isSpace
			continue
		}
		if isSpace != inSpace {
			tokens = append(tokens, s[start:i])
			start = i
			inSpace = isSpace
		}
	}
	if len(s) > 0 {
		tokens = append(tokens, s[start:])
	}
	return tokens
}

// diffOriginal returns the original split into colored segments: changed=true
// for words the proposal edited or removed, changed=false for words it kept.
// Whitespace carries no visible color (we don't strike through), so it joins
// whichever segment precedes it — fewer segments, identical rendering.
func diffOriginal(original, proposed string) []diffSegment {
	plain := []diffSegment{{text: original}}
	if original == "" {
		return plain
	}

	origTokens := splitWords(original)

	// Pull out just the words (with their token positions) for the LCS.
	var origWords []string
	var origWordToken []int
	for i, t := range origTokens {
		if !isSpaceToken(t) {
			origWords = append(origWords, t)
			origWordToken = append(origWordToken, i)
		}
	}
	var propWords []string
	for _, t := range splitWords(proposed) {
		if !isSpaceToken(t) {
			propWords = append(propWords, t)
		}
	}
	if len(origWords) > maxDiffWords || len(propWords) > maxDiffWords {
		return plain
	}

	kept := lcsKeep(origWords, propWords)

	// changed flag per original token; whitespace tokens stay false here.
	changed := make([]bool, len(origTokens))
	for wi, ti := range origWordToken {
		changed[ti] = !kept[wi]
	}

	// Merge adjacent tokens into segments of one color.
	var segs []diffSegment
	for i, t := range origTokens {
		flag := changed[i]
		if isSpaceToken(t) && len(segs) > 0 {
			flag = segs[len(segs)-1].changed // whitespace: invisible, so merge
		}
		if len(segs) > 0 && segs[len(segs)-1].changed == flag {
			segs[len(segs)-1].text += t
		} else {
			segs = append(segs, diffSegment{text: t, changed: flag})
		}
	}
	return segs
}

// lcsKeep returns, for each word of a, whether it belongs to a longest common
// subsequence of a and b — i.e. whether the proposal kept that word. Standard
// dynamic-programming LCS: dp[i][j] is the LCS length of a[i:] vs b[j:], then
// a single walk from (0,0) marks the matched words.
func lcsKeep(a, b []string) []bool {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				dp[i][j] = dp[i+1][j+1] + 1
			case dp[i+1][j] >= dp[i][j+1]:
				dp[i][j] = dp[i+1][j]
			default:
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	kept := make([]bool, n)
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case a[i] == b[j]:
			kept[i] = true
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			i++
		default:
			j++
		}
	}
	return kept
}
