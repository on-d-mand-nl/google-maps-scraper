//nolint:testpackage // Exercise the unexported scroll helper using the existing browser mock.
package gmaps

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScrollPreservesFeedAndDocumentFallback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		first    any
		firstErr error
		height   any
		fallback bool
	}{
		{name: "feed integer height", first: true, height: 100},
		{name: "feed floating height", first: true, height: 100.0},
		{name: "document fallback", first: false, height: 100, fallback: true},
		{name: "initial evaluation error still scrolls", firstErr: errors.New("evaluation failed"), height: 100},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			page := &mockBrowserPage{evalFn: func(js string, _ ...any) (any, error) {
				calls++
				if calls == 1 {
					return tc.first, tc.firstErr
				}

				if tc.fallback {
					require.Contains(t, js, "window.scrollBy(0, 500)")
				}

				return tc.height, nil
			}}
			depth, err := scroll(t.Context(), page, 3, "feed")
			require.NoError(t, err)
			require.Equal(t, 3, depth)
		})
	}
}

func TestScrollRejectsNonBooleanElementCheck(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		value any
	}{
		{name: "nil"}, {name: "number", value: 1}, {name: "string", value: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			page := &mockBrowserPage{evalFn: func(string, ...any) (any, error) { return tc.value, nil }}
			depth, err := scroll(t.Context(), page, 3, "feed")
			require.ErrorContains(t, err, "expected bool")
			require.Zero(t, depth)
		})
	}
}
