package gmaps_test

import (
	"bytes"
	"encoding/gob"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gosom/google-maps-scraper/gmaps"
)

func TestGmapJobDecodesLegacyValidator(t *testing.T) {
	t.Parallel()

	// Encoded using the pre-cleanup GmapJob layout at commit 60f6e99.
	// Existing queued/resumable jobs must retain their validator and custom flags.
	data, err := os.ReadFile("testdata/legacy_validator_job.gob")
	require.NoError(t, err)

	var job gmaps.GmapJob
	require.NoError(t, gob.NewDecoder(bytes.NewReader(data)).Decode(&job))
	require.Equal(t, "legacy-input", job.ID)
	require.Equal(t, "https://validator.invalid/check", job.ValidatePlaceIdUrl)
	require.True(t, job.WriterManagedCompletion)
	require.True(t, job.ExtractExtraReviews)
}
