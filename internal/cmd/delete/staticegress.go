package delete

import (
	"context"

	networking "github.com/ninech/apis/networking/v1alpha1"
	"github.com/ninech/nctl/api"
)

type staticEgressCmd struct {
	ResourceCmd
}

func (cmd *staticEgressCmd) Run(ctx context.Context, client *api.Client) error {
	ctx, cancel := context.WithTimeout(ctx, cmd.WaitTimeout)
	defer cancel()

	staticEgress := &networking.StaticEgress{Name: cmd.Name, Namespace: client.Project}
	return cmd.newDeleter(staticEgress, networking.StaticEgressKind).deleteResource(ctx, client, cmd.WaitTimeout, cmd.Wait, cmd.Force)
}
