package gmaps_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/gosom/google-maps-scraper/gmaps"
	"github.com/stretchr/testify/require"
)

func TestPaginatedSearchPreservesCustomViewportAndZoom(t *testing.T) {
	params := gmaps.MapSearchParams{
		Query: "cafes", Hl: "en", ViewportW: 640, ViewportH: 480,
		Location: gmaps.MapLocation{Lat: 35, Lon: 33, ZoomLvl: 14, Radius: 10000},
	}
	original := params
	first := gmaps.NewSearchJob(&params, gmaps.WithSearchJobDepth(3))
	require.Equal(t, original, params, "creating a job must not mutate caller configuration")

	firstPB := first.GetURLParams()["pb"]
	require.Contains(t, firstPB, "!1i1000!2i1000!")
	_, next, err := first.Process(context.Background(), searchResponse(t, 0, 20, false))
	require.NoError(t, err)
	require.Len(t, next, 1)
	require.Equal(t, strings.Replace(firstPB, "!7i20!8i0!", "!7i20!8i20!", 1), next[0].GetURLParams()["pb"])

	params.Location.ZoomLvl = 15
	closer := gmaps.NewSearchJob(&params)
	altitude := func(pb string) float64 {
		t.Helper()

		_, value, ok := strings.Cut(pb, "!1d")
		require.True(t, ok)

		value, _, _ = strings.Cut(value, "!")
		result, err := strconv.ParseFloat(value, 64)
		require.NoError(t, err)

		return result
	}
	require.InDelta(t, altitude(firstPB)/2, altitude(closer.GetURLParams()["pb"]), 0.000001)
}
