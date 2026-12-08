package update

import (
	"bytes"
	"testing"

	"github.com/alecthomas/kong"
	apps "github.com/ninech/apis/apps/v1alpha1"
	storage "github.com/ninech/apis/storage/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/format"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestUpdateLabels(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		existing   map[string]string
		args       []string
		want       map[string]string
		wantOutput string
	}{
		"add label": {
			args:       []string{"--label", "review-app=true"},
			want:       map[string]string{"review-app": "true"},
			wantOutput: "updated",
		},
		"overwrite and keep others": {
			existing:   map[string]string{"a": "1", "b": "2"},
			args:       []string{"--label", "a=3"},
			want:       map[string]string{"a": "3", "b": "2"},
			wantOutput: "updated",
		},
		"multiple labels": {
			args:       []string{"--label", "a=1", "--label", "b=2"},
			want:       map[string]string{"a": "1", "b": "2"},
			wantOutput: "updated",
		},
		"remove label": {
			existing:   map[string]string{"a": "1", "b": "2"},
			args:       []string{"--label", "a-"},
			want:       map[string]string{"b": "2"},
			wantOutput: "updated",
		},
		"set and remove": {
			existing:   map[string]string{"a": "1"},
			args:       []string{"--label", "b=2", "--label", "a-"},
			want:       map[string]string{"b": "2"},
			wantOutput: "updated",
		},
		"no change": {
			existing:   map[string]string{"a": "1"},
			args:       []string{"--label", "a=1"},
			want:       map[string]string{"a": "1"},
			wantOutput: "no changes",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			apiClient := testutil.SetupClient(t)
			created := bucketUser("user", apiClient.Project, "nine-es34")
			created.SetLabels(tc.existing)
			is.NoError(apiClient.Create(t.Context(), created))

			out := &bytes.Buffer{}
			is.NoError(runUpdate(t, apiClient, out, append([]string{"bucketuser", created.Name}, tc.args...)))
			is.Contains(out.String(), tc.wantOutput)

			updated := &storage.BucketUser{}
			is.NoError(apiClient.Get(t.Context(), api.ObjectName(created), updated))
			is.Equal(tc.want, updated.GetLabels())
		})
	}
}

// TestUpdateInvalidLabelFlag ensures kong rejects an invalid --label before
// anything is updated.
func TestUpdateInvalidLabelFlag(t *testing.T) {
	t.Parallel()

	for _, arg := range []string{"in valid=1", "a=in valid", "in valid-", "novalue"} {
		t.Run(arg, func(t *testing.T) {
			t.Parallel()

			var cmd struct{ ResourceCmd }
			_, err := kong.Must(&cmd, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).
				Parse([]string{"name", "--label", arg})
			require.Error(t, err)
		})
	}
}

// TestUpdateConfigLabels ensures --label works on update config, which does
// not embed [ResourceCmd].
func TestUpdateConfigLabels(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		existing map[string]string
		args     []string
		want     map[string]string
	}{
		"add label": {
			args: []string{"--label", "review-app=true"},
			want: map[string]string{"review-app": "true"},
		},
		"set and remove": {
			existing: map[string]string{"a": "1", "c": "3"},
			args:     []string{"--label", "b=2", "--label", "a-"},
			want:     map[string]string{"b": "2", "c": "3"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			apiClient := testutil.SetupClient(t)
			existing := &apps.ProjectConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      apiClient.Project,
					Namespace: apiClient.Project,
					Labels:    tc.existing,
				},
			}
			is.NoError(apiClient.Create(t.Context(), existing))

			vars, err := application.KongVars()
			is.NoError(err)
			var cmd configCmd
			_, err = kong.Must(&cmd, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).
				Parse(tc.args)
			is.NoError(err)
			is.NoError(cmd.Run(t.Context(), apiClient))

			updated := &apps.ProjectConfig{}
			is.NoError(apiClient.Get(t.Context(), api.ObjectName(existing), updated))
			is.Equal(tc.want, updated.GetLabels())
		})
	}
}
