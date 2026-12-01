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
		ResourceCmd: ResourceCmd{
			Name:   "labelled",
			Labels: map[string]string{"review-app": "true", "example.com/pr": "123"},
		},
		Location: "nine-es34",
	}
	is.NoError(cmd.Run(t.Context(), apiClient))

	created := &storage.BucketUser{}
	is.NoError(apiClient.Get(t.Context(), api.NamespacedName(cmd.Name, apiClient.Project), created))
	is.Equal(map[string]string{"review-app": "true", "example.com/pr": "123"}, created.GetLabels())
}

func TestCreateWithInvalidLabels(t *testing.T) {
	t.Parallel()

	apiClient := testutil.SetupClient(t)

	for name, labels := range map[string]map[string]string{
		"invalid key":   {"no spaces allowed": "x"},
		"invalid value": {"key": "no spaces allowed"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := bucketUserCmd{
				ResourceCmd: ResourceCmd{Name: "invalid-labels", Labels: labels},
				Location:    "nine-es34",
			}
			require.Error(t, cmd.Run(t.Context(), apiClient))
		})
	}
}
