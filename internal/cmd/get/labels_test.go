package get

import (
	"bytes"
	"testing"

	apps "github.com/ninech/apis/apps/v1alpha1"
	management "github.com/ninech/apis/management/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	storage "github.com/ninech/apis/storage/v1alpha1"
	"github.com/ninech/nctl/internal/application"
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
			is.NoError(cmd.Selector.UnmarshalText([]byte(tc.selector)))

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

// TestGetSelectorCombinesWithApplicationName ensures the user's selector
// does not replace the application name label filter of get builds.
func TestGetSelectorCombinesWithApplicationName(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	build := func(name, app string) *apps.Build {
		b := &apps.Build{}
		b.SetName(name)
		b.SetNamespace(testutil.DefaultProject)
		b.SetLabels(map[string]string{application.ApplicationNameLabel: app, "env": "prod"})
		return b
	}
	apiClient := testutil.SetupClient(t,
		testutil.WithNameIndexFor(&apps.Build{}),
		testutil.WithObjects(build("foo-build", "foo"), build("bar-build", "bar")),
	)

	buf := &bytes.Buffer{}
	get := NewTestCmd(t, buf, noHeader)
	is.NoError(get.Selector.UnmarshalText([]byte("env=prod")))

	is.NoError((&buildCmd{ApplicationName: "foo"}).Run(t.Context(), apiClient, get))
	is.Equal(1, testutil.CountLines(buf.String()), buf.String())
	is.Contains(buf.String(), "foo-build")
	is.NotContains(buf.String(), "bar-build")
}

func TestGetProjectsWithSelector(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	const organization = "evilcorp"
	projects := testutil.Projects(organization, "review-1", "review-2", "prod")
	for _, p := range projects[:2] {
		p.SetLabels(map[string]string{"review-app": "true"})
	}
	apiClient := testutil.SetupClient(t,
		testutil.WithObjects(projects...),
		testutil.WithKubeconfig(),
		testutil.WithNameIndexFor(&management.Project{}),
		testutil.WithOrganization(organization),
	)

	buf := &bytes.Buffer{}
	get := NewTestCmd(t, buf, noHeader)
	is.NoError(get.Selector.UnmarshalText([]byte("review-app=true")))

	is.NoError((&projectCmd{}).Run(t.Context(), apiClient, get))
	is.Equal(2, testutil.CountLines(buf.String()), buf.String())
	is.Contains(buf.String(), "review-1")
	is.Contains(buf.String(), "review-2")
	is.NotContains(buf.String(), "prod")
}

func TestGetAllWithSelector(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	const organization = "evilcorp"
	review := testApplication("review", "dev")
	review.SetLabels(map[string]string{"review-app": "true"})
	apiClient := testutil.SetupClient(t,
		testutil.WithProjects("dev"),
		testutil.WithDefaultProject("dev"),
		testutil.WithObjects(review, testApplication("prod", "dev"), testRelease("pear", "dev")),
		testutil.WithKubeconfig(),
		testutil.WithOrganization(organization),
	)

	buf := &bytes.Buffer{}
	get := NewTestCmd(t, buf, noHeader)
	is.NoError(get.Selector.UnmarshalText([]byte("review-app=true")))

	is.NoError((&allCmd{}).Run(t.Context(), apiClient, get))
	is.Equal(1, testutil.CountLines(buf.String()), buf.String())
	is.Contains(buf.String(), "review")
}
