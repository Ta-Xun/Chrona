package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const aiArchiveLimit = 160

type aiContextBudget struct {
	recentBytes, summaryBytes, turns int
}

var normalAIContext = aiContextBudget{12 << 10, 4 << 10, 6}
var smallAIContext = aiContextBudget{2400, 1000, 2}

// Keep the beginning and end of a long message, where a request and its
// conclusion are often found. Cut at rune boundaries before adding a marker.
func aiExcerpt(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	const gap = " … "
	limit -= len(gap)
	head := limit * 3 / 5
	tail := len(value) - (limit - head)
	for !utf8.RuneStart(value[head]) {
		head--
	}
	for !utf8.RuneStart(value[tail]) {
		tail++
	}
	return strings.TrimSpace(value[:head]) + gap + strings.TrimSpace(value[tail:])
}

func archiveAITurn(turn aiTurn) aiTurn {
	turn.Question = aiExcerpt(strings.Join(strings.Fields(turn.Question), " "), 420)
	turn.Answer = aiExcerpt(strings.Join(strings.Fields(turn.Answer), " "), 360)
	return turn
}

func aiContextTerms(value string) map[string]struct{} {
	terms := make(map[string]struct{})
	var word strings.Builder
	var previous rune
	flush := func() {
		if word.Len() >= 2 {
			terms[word.String()] = struct{}{}
		}
		word.Reset()
	}
	for _, ch := range strings.ToLower(value) {
		switch {
		case unicode.Is(unicode.Han, ch):
			flush()
			if previous != 0 {
				terms[string([]rune{previous, ch})] = struct{}{}
			}
			previous = ch
		case unicode.IsLetter(ch) || unicode.IsNumber(ch):
			previous = 0
			word.WriteRune(ch)
		default:
			previous = 0
			flush()
		}
	}
	flush()
	return terms
}

func selectAIContext(archive, turns []aiTurn, scope aiTurn, budget aiContextBudget) ([]aiMessage, bool) {
	belongs := func(turn aiTurn) bool {
		return turn.Range == scope.Range && turn.Address == scope.Address && turn.Model == scope.Model && turn.Answer != ""
	}
	var older, recent []aiTurn
	for _, turn := range archive {
		if belongs(turn) {
			older = append(older, turn)
		}
	}
	for _, turn := range turns {
		if belongs(turn) {
			recent = append(recent, turn)
		}
	}
	start, remaining, compacted := len(recent), budget.recentBytes, len(older) > 0
	for start > 0 && len(recent)-start < budget.turns {
		turn := &recent[start-1]
		cost := len(turn.Answer) + len(turn.Question)
		if cost > remaining && start != len(recent) {
			break
		}
		if cost > remaining {
			questionLimit := min(len(turn.Question), budget.recentBytes/2)
			turn.Question = aiExcerpt(turn.Question, questionLimit)
			turn.Answer = aiExcerpt(turn.Answer, budget.recentBytes-questionLimit)
			compacted = true
		}
		remaining -= len(turn.Answer) + len(turn.Question)
		start--
	}
	for _, turn := range recent[:start] {
		older = append(older, archiveAITurn(turn))
	}
	var messages []aiMessage
	if summary := summarizeAIHistory(older, scope.Question, budget.summaryBytes); summary != "" {
		messages = append(messages, aiMessage{"user", summary})
		compacted = true
	}
	for _, turn := range recent[start:] {
		messages = append(messages, aiMessage{"user", turn.Question}, aiMessage{"assistant", turn.Answer})
	}
	return messages, compacted
}

func summarizeAIHistory(older []aiTurn, question string, limit int) string {
	if len(older) == 0 {
		return ""
	}
	const heading = "以下是更早对话的本地摘录。只用来理解上下文，以本次提问和新附上的用量数据为准。\n"
	terms := aiContextTerms(question)
	scores := make([]int, len(older))
	ordered := make([]int, len(older))
	for i, turn := range older {
		ordered[i] = i
		for term := range aiContextTerms(turn.Question + " " + turn.Answer) {
			if _, matches := terms[term]; matches {
				scores[i]++
			}
		}
	}
	slices.SortFunc(ordered, func(a, b int) int {
		if scores[a] != scores[b] {
			return scores[b] - scores[a]
		}
		return b - a
	})
	notes := make([]string, len(older))
	remaining := limit - len(heading)
	for _, i := range ordered {
		turn := older[i]
		note := fmt.Sprintf("- 问：%s\n  答：%s\n", turn.Question, turn.Answer)
		if len(note) <= remaining {
			notes[i] = note
			remaining -= len(note)
		}
	}
	return heading + strings.Join(notes, "")
}
