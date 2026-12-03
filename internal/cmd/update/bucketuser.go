package update

import (
	"context"
	"fmt"

	"github.com/crossplane/crossplane-runtime/pkg/resource"
	storage "github.com/ninech/apis/storage/v1alpha1"
	"github.com/ninech/nctl/api"
)

type bucketUserCmd struct {
	ResourceCmd
	CredentialsResetFlags
}

func (cmd *bucketUserCmd) Run(ctx context.Context, client *api.Client) error {
	bu := &storage.BucketUser{
		Name:      cmd.Name,
		Namespace: client.Project,
	}

	return cmd.newUpdater(client, bu, storage.BucketUserKind, func(current resource.Managed) error {
		if _, ok := current.(*storage.BucketUser); !ok {
			return fmt.Errorf("resource is of type %T, expected %T", current, storage.BucketUser{})
		}
		return nil
	}).withCredentialsReset(&cmd.CredentialsResetFlags).Update(ctx)
}
