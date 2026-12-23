// dots.go: spoken "dot", part of the spoken comma / new line switch. "album dot
// update" becomes "album.update", and "one nine two dot one six eight" becomes
// "192.168". No AI involved.
package main

import (
	"regexp"
	"strconv"
	"strings"
)

// dotStaysAfter are words that mean "dot" is being talked about ("a red dot",
// "polka dot", "to dot the i's").
var dotStaysAfter = wordSet("a an the this that these those each every no another some any " +
	"my your his her its our their red blue green yellow black white orange purple pink gray grey " +
	"big small little tiny polka single same last first second next to on of")

// dotStaysBefore are words that don't follow a spoken "." ("the dot on it").
var dotStaysBefore = wordSet("a an the on of in is are was were and or at to for with matrix i's")

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	unitWords = map[string]int{"zero": 0, "oh": 0, "one": 1, "two": 2, "three": 3, "four": 4,
		"five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9}
	teenWords = map[string]int{"ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14,
		"fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19}
	tensWords = map[string]int{"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60,
		"seventy": 70, "eighty": 80, "ninety": 90}

	// digitChain is what has already been written as digits: "5", "192.168".
	digitChain = regexp.MustCompile(`^\d+(\.\d+)*$`)
)

// splitTail separates a word from the punctuation after it.
func splitTail(word string) (core, tail string) {
	core = strings.TrimRight(word, ",.;:!?…")
	return core, word[len(core):]
}

// isNumber reports whether a word (without punctuation) says a number.
func isNumber(core string) bool {
	w := strings.ToLower(core)
	if digitChain.MatchString(w) {
		return true
	}
	if a, b, ok := strings.Cut(w, "-"); ok {
		_, tens := tensWords[a]
		_, unit := unitWords[b]
		return tens && unit
	}
	_, u := unitWords[w]
	_, te := teenWords[w]
	_, tn := tensWords[w]
	return u || te || tn || w == "hundred"
}

// digits writes a run of number words as digits: "one ninety two" is "192",
// "one hundred sixty eight" is "168".
func digits(words []string) string {
	var out strings.Builder
	for i := 0; i < len(words); i++ {
		core, _ := splitTail(words[i])
		w := strings.ReplaceAll(strings.ToLower(core), "-", " ")
		if n, ok := unitWords[w]; ok && i+1 < len(words) {
			if next, _ := splitTail(words[i+1]); strings.EqualFold(next, "hundred") {
				value, j := n*100, i+2
				if j < len(words) {
					rest, _ := splitTail(words[j])
					rest = strings.ToLower(rest)
					if a, b, ok := strings.Cut(rest, "-"); ok {
						value, j = value+tensWords[a]+unitWords[b], j+1
					} else if v, ok := teenWords[rest]; ok {
						value, j = value+v, j+1
					} else if v, ok := tensWords[rest]; ok {
						value, j = value+v, j+1
						if j < len(words) {
							if last, _ := splitTail(words[j]); unitWords[strings.ToLower(last)] > 0 {
								value, j = value+unitWords[strings.ToLower(last)], j+1
							}
						}
					} else if v, ok := unitWords[rest]; ok {
						value, j = value+v, j+1
					}
				}
				out.WriteString(strconv.Itoa(value))
				i = j - 1
				continue
			}
		}
		parts := strings.Fields(w)
		switch {
		case digitChain.MatchString(w):
			out.WriteString(w)
		case len(parts) == 2: // "ninety-two"
			out.WriteString(strconv.Itoa(tensWords[parts[0]] + unitWords[parts[1]]))
		case tensWords[w] > 0:
			value := tensWords[w]
			if i+1 < len(words) {
				if next, _ := splitTail(words[i+1]); unitWords[strings.ToLower(next)] > 0 {
					value += unitWords[strings.ToLower(next)]
					i++
				}
			}
			out.WriteString(strconv.Itoa(value))
		case teenWords[w] > 0:
			out.WriteString(strconv.Itoa(teenWords[w]))
		case w == "hundred":
			out.WriteString("100")
		default:
			out.WriteString(strconv.Itoa(unitWords[w]))
		}
	}
	return out.String()
}

// joinDots turns each spoken "dot" between two words into "." with no spaces.
// Running it twice changes nothing, so it can run on each piece and again on
// the whole recording (a pause can fall in the middle of an address).
func joinDots(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = joinDotsLine(line)
	}
	return strings.Join(lines, "\n")
}

func joinDotsLine(line string) string {
	words := strings.Fields(line)
	var out []string
	changed := false
	for i := 0; i < len(words); i++ {
		core, _ := splitTail(words[i])
		if !strings.EqualFold(core, "dot") || len(out) == 0 {
			out = append(out, words[i])
			continue
		}
		prev, prevTail := splitTail(out[len(out)-1])
		// The speech model ends a piece with "." or ","; "?" and "!" are real.
		if prev == "" || strings.Trim(prevTail, ",.") != "" || dotStaysAfter[strings.ToLower(prev)] {
			out = append(out, words[i])
			continue
		}

		// The number that ends just before "dot", if there is one.
		start := len(out)
		if isNumber(prev) {
			start--
			for !strings.Contains(prev, ".") && start > 0 {
				c, tail := splitTail(out[start-1])
				if tail != "" || !isNumber(c) || strings.Contains(c, ".") {
					break
				}
				start--
			}
		}
		left := out[start:]

		if i+1 == len(words) {
			// Nothing after "dot": only an address cut off by a pause.
			if len(left) > 1 || len(left) == 1 && strings.Contains(prev, ".") {
				out = append(out[:start], digits(left)+".")
				changed = true
			} else {
				out = append(out, words[i])
			}
			continue
		}
		next, _ := splitTail(words[i+1])
		if next == "" || dotStaysBefore[strings.ToLower(next)] {
			out = append(out, words[i])
			continue
		}

		// The number that starts just after "dot".
		end := i + 1
		for end < len(words) {
			c, tail := splitTail(words[end])
			if !isNumber(c) {
				break
			}
			end++
			if tail != "" {
				break
			}
		}
		changed = true
		if len(left) > 0 && end > i+1 {
			_, tail := splitTail(words[end-1])
			out = append(out[:start], digits(left)+"."+digits(words[i+1:end])+tail)
			i = end - 1
		} else {
			out[len(out)-1] = prev + "." + words[i+1]
			i++
		}
	}
	// A trailing "192." left by an earlier pass, followed by the rest.
	for j := 0; j+1 < len(out); j++ {
		head, ok := strings.CutSuffix(out[j], ".")
		if !ok || !strings.Contains(head, ".") || !digitChain.MatchString(head) {
			continue
		}
		if c, tail := splitTail(out[j+1]); digitChain.MatchString(c) {
			out[j] = head + "." + c + tail
			out = append(out[:j+1], out[j+2:]...)
			changed = true
		}
	}
	if !changed {
		return line
	}
	return strings.Join(out, " ")
}
