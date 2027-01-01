package family_tasks

import "testing"

func TestValidateAndScoreMemoryGame(t *testing.T) {
	t.Run("rejects missing moves and time", func(t *testing.T) {
		_, err := validateAndScoreMemoryGame(
			map[string]any{"game": "MEMORY_MATCH"},
			map[string]any{"score": float64(100)},
		)
		if err == nil {
			t.Fatal("expected error when moves/time_seconds are missing")
		}
	})

	t.Run("rejects impossible moves below pair count", func(t *testing.T) {
		_, err := validateAndScoreMemoryGame(
			map[string]any{"game": "MEMORY_MATCH", "difficulty": "MEDIUM"},
			map[string]any{"moves": float64(3), "time_seconds": float64(15), "score": float64(100)},
		)
		if err == nil {
			t.Fatal("expected error for moves < pairCount")
		}
	})

	t.Run("rejects impossibly fast completion", func(t *testing.T) {
		_, err := validateAndScoreMemoryGame(
			map[string]any{"game": "MEMORY_MATCH", "difficulty": "MEDIUM"},
			map[string]any{"moves": float64(6), "time_seconds": float64(1), "score": float64(100)},
		)
		if err == nil {
			t.Fatal("expected error for time_seconds < pairCount")
		}
	})

	t.Run("recomputes score ignoring spoofed client score", func(t *testing.T) {
		// MEDIUM (6 pairs), moves=11 -> penalty 10, time=18 -> penalty 9 => score=81
		got, err := validateAndScoreMemoryGame(
			map[string]any{"game": "MEMORY_MATCH"},
			map[string]any{"moves": float64(11), "time_seconds": float64(18), "score": float64(99999)},
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != 81 {
			t.Fatalf("expected recomputed score 81, got %d", got)
		}
	})

	t.Run("supports EASY difficulty (4 pairs)", func(t *testing.T) {
		// EASY (4 pairs), moves=5 -> penalty 2, time=9 -> penalty 4 => score=94
		got, err := validateAndScoreMemoryGame(
			map[string]any{"game": "MEMORY", "difficulty": "EASY"},
			map[string]any{"moves": float64(5), "time_seconds": float64(9), "score": float64(100)},
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != 94 {
			t.Fatalf("expected recomputed score 94, got %d", got)
		}
	})
}
