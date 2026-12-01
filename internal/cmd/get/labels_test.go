package get

import (
	"bytes"
	"testing"

	meta "github.com/ninech/apis/meta/v1alpha1"
	storage "github.com/ninech/apis/storage/v1alpha1"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestGetWithSelector(t *testing.T) {
	t.Parallel()

	// objects returns fresh objects for every sub-test, as the fake client
	// mutates them (e.g. sets the resource version) when they are added.
	objects := func() []client.Object {
		reviewApp := bucketUser("review", testutil.DefaultProject, meta.LocationNineES34)
		reviewApp.SetLabels(map[string]string{"review-app": "true", "pr": "42"})
		otherReviewApp := bucketUser("other-review", testutil.DefaultProject, meta.LocationNineES34)
		otherReviewApp.SetLabels(map[string]string{"review-app": "true", "pr": "43"})
		prod := bucketUser("prod", testutil.DefaultProject, meta.LocationNineES34)
		return []client.Object{reviewApp, otherReviewApp, prod}
	}

	for name, tc := range map[string]struct {
		selector    string
		wantNames   []string
		wantMissing []string
		wantErr     bool
	}{
		"equality": {
			selector:    "review-app=true",
			wantNames:   []string{"review", "other-review"},
			wantMissing: []string{"prod"},
		},
		"multiple requirements": {
			selector:    "review-app=true,pr=42",
			wantNames:   []string{"review"},
			wantMissing: []string{"other-review", "prod"},
		},
		"not exists": {
			selector:    "!review-app",
			wantNames:   []string{"prod"},
			wantMissing: []string{"review"},
		},
		"no match": {
			selector: "review-app=false",
			wantErr:  true,
		},
		"invalid selector": {
			selector: "review-app===",
			wantErr:  true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			apiClient := testutil.SetupClient(t,
				testutil.WithObjects(objects()...),
				testutil.WithNameIndexFor(&storage.BucketUser{}),
			)
			buf := &bytes.Buffer{}
			cmd := NewTestCmd(t, buf, noHeader)
			cmd.Selector = tc.selector

			err := (&bucketUserCmd{}).Run(t.Context(), apiClient, cmd)
			if tc.wantErr {
				is.Error(err)
				return
			}
			is.NoError(err)
			is.Equal(len(tc.wantNames), testutil.CountLines(buf.String()), buf.String())
			for _, n := range tc.wantNames {
				is.Contains(buf.String(), n)
			}
			for _, n := range tc.wantMissing {
				is.NotContains(buf.String(), " "+n+" ")
			}
		})
	}
}
