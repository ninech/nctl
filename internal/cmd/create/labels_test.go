package create

import (
	"testing"

	"github.com/alecthomas/kong"
	apps "github.com/ninech/apis/apps/v1alpha1"
	storage "github.com/ninech/apis/storage/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/format"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestCreateWithLabels(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	apiClient := testutil.SetupClient(t)

	cmd := bucketUserCmd{
		Name:     "labelled",
		Location: "nine-es34",
	}
	is.NoError(cmd.Labels.UnmarshalText([]byte("review-app=true")))
	is.NoError(cmd.Labels.UnmarshalText([]byte("example.com/pr=123")))
	is.NoError(cmd.Run(t.Context(), apiClient))

	created := &storage.BucketUser{}
	is.NoError(apiClient.Get(t.Context(), api.NamespacedName(cmd.Name, apiClient.Project), created))
	is.Equal(map[string]string{"review-app": "true", "example.com/pr": "123"}, created.GetLabels())
}

// TestCreateLabelFlag ensures kong parses --label with [flag.NewLabels], so
// invalid labels fail before anything is created.
func TestCreateLabelFlag(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		args    []string
		want    map[string]string
		wantErr bool
	}{
		"repeated":      {args: []string{"--label", "a=1", "--label", "b=2"}, want: map[string]string{"a": "1", "b": "2"}},
		"invalid label": {args: []string{"--label", "in valid=1"}, wantErr: true},
		"removal":       {args: []string{"--label", "a-"}, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			var cmd struct{ ResourceCmd }
			_, err := kong.Must(&cmd, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).
				Parse(append([]string{"name"}, tc.args...))
			if tc.wantErr {
				is.Error(err)
				return
			}
			is.NoError(err)
			is.Equal(tc.want, cmd.Labels.Apply(nil))
		})
	}
}

// TestCreateConfigWithLabels ensures --label works on create config, which
// does not embed [ResourceCmd].
func TestCreateConfigWithLabels(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	apiClient := testutil.SetupClient(t)

	vars, err := application.KongVars()
	is.NoError(err)
	var cmd configCmd
	_, err = kong.Must(&cmd, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).
		Parse([]string{"--label", "review-app=true", "--label", "example.com/pr=123"})
	is.NoError(err)
	is.NoError(cmd.Run(t.Context(), apiClient))

	created := &apps.ProjectConfig{}
	is.NoError(apiClient.Get(t.Context(), api.NamespacedName(apiClient.Project, apiClient.Project), created))
	is.Equal(map[string]string{"review-app": "true", "example.com/pr": "123"}, created.GetLabels())
}
