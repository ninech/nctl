package create

import (
	"testing"

	storage "github.com/ninech/apis/storage/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestCreateWithLabels(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	apiClient := testutil.SetupClient(t)

	cmd := bucketUserCmd{
		ResourceCmd: ResourceCmd{Name: "labelled"},
		Location:    "nine-es34",
	}
	is.NoError(cmd.Labels.UnmarshalText([]byte("review-app=true")))
	is.NoError(cmd.Labels.UnmarshalText([]byte("example.com/pr=123")))
	is.NoError(cmd.Run(t.Context(), apiClient))

	created := &storage.BucketUser{}
	is.NoError(apiClient.Get(t.Context(), api.NamespacedName(cmd.Name, apiClient.Project), created))
	is.Equal(map[string]string{"review-app": "true", "example.com/pr": "123"}, created.GetLabels())
}
