package family_tasks

import (
	"fmt"
	"math"
	"strings"
)

func toIntStrict(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return 0, false
		}
		return int(n), true
	default:
		return 0, false
	}
}

// validateAndScoreMemoryGame prevents client-side score spoofing on legacy
// MEMORY and MEMORY_MATCH MINI_GAME tasks by requiring plausible moves and
// elapsed time, then recomputing score authoritatively on the server.
func validateAndScoreMemoryGame(cfg map[string]any, answers map[string]any) (int, error) {
	diff, _ := cfg["difficulty"].(string)
	pairCount := 6 // MEDIUM default (matches MiniGameModal.tsx)
	switch strings.ToUpper(strings.TrimSpace(diff)) {
	case "EASY":
		pairCount = 4
	case "HARD":
		pairCount = 8
	}

	moves, okMoves := toIntStrict(answers["moves"])
	if !okMoves {
		return 0, fmt.Errorf("jumlah langkah (moves) wajib dikirim")
	}
	timeSec, okTime := toIntStrict(answers["time_seconds"])
	if !okTime {
		return 0, fmt.Errorf("durasi permainan (time_seconds) wajib dikirim")
	}

	if moves < pairCount || moves > 200 {
		return 0, fmt.Errorf("jumlah langkah (%d) tidak valid untuk %d pasang kartu", moves, pairCount)
	}
	// Minimum plausible duration: ~1s per pair
	if timeSec < pairCount || timeSec > 3600 {
		return 0, fmt.Errorf("durasi permainan (%ds) tidak masuk akal", timeSec)
	}

	timePenalty := timeSec / 2
	if timePenalty > 20 {
		timePenalty = 20
	}
	movesPenalty := (moves - pairCount) * 2
	if movesPenalty < 0 {
		movesPenalty = 0
	}
	score := 100 - movesPenalty - timePenalty
	if score < 60 {
		score = 60
	}
	if score > 100 {
		score = 100
	}
	return score, nil
}
