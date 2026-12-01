// Package update contains the commands for updating resources.
package update

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"

	"github.com/crossplane/crossplane-runtime/pkg/resource"
	infra "github.com/ninech/apis/infrastructure/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/cli"
	"github.com/ninech/nctl/internal/format"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/conversion"
)

type Cmd struct {
	Application         applicationCmd       `cmd:"" group:"update-apps" name:"application" aliases:"app,application" help:"Update an existing deplo.io Application."`
	APIServiceAccount   apiServiceAccountCmd `cmd:"" group:"update-access" name:"apiserviceaccount" aliases:"asa" help:"Update an API Service Account."`
	ProjectConfig       configCmd            `cmd:"" group:"update-apps" name:"project-config" aliases:"config" help:"Update an existing deplo.io Project Configuration."`
	Project             projectCmd           `cmd:"" group:"update-access" name:"project"  help:"Update an existing Project."`
	MySQL               mySQLCmd             `cmd:"" group:"update-storage" name:"mysql" help:"Update an existing MySQL instance."`
	MySQLDatabase       mysqlDatabaseCmd     `cmd:"" group:"update-storage" name:"mysqldatabase" help:"Update an existing MySQL database."`
	Postgres            postgresCmd          `cmd:"" group:"update-storage" name:"postgres" help:"Update an existing PostgreSQL instance."`
	PostgresDatabase    postgresDatabaseCmd  `cmd:"" group:"update-storage" name:"postgresdatabase" help:"Update an existing PostgreSQL database."`
	KeyValueStore       keyValueStoreCmd     `cmd:"" group:"update-storage" name:"keyvaluestore" aliases:"kvs" help:"Update an existing KeyValueStore instance."`
	OpenSearch          openSearchCmd        `cmd:"" group:"update-storage" name:"opensearch" aliases:"os" help:"Update an existing OpenSearch cluster."`
	CloudVirtualMachine cloudVMCmd           `cmd:"" group:"update-infra" name:"cloudvirtualmachine" aliases:"cloudvm" help:"Update a CloudVM."`
	ServiceConnection   serviceConnectionCmd `cmd:"" group:"update-network" name:"serviceconnection" aliases:"sc" help:"Update a ServiceConnection."`
	StaticEgress        staticEgressCmd      `cmd:"" group:"update-network" name:"staticegress" aliases:"se" help:"Update a StaticEgress."`
	BucketUser          bucketUserCmd        `cmd:"" group:"update-storage" name:"bucketuser" aliases:"bu" help:"Update a BucketUser."`
	Bucket              bucketCmd            `cmd:"" group:"update-storage" name:"bucket" help:"Update a Bucket."`
	Grafana             grafanaCmd           `cmd:"" group:"update-observability" name:"grafana" help:"Update an existing Grafana instance."`
}

// ResourceCmd is the shared base for the update sub-commands.
//
// It has to be exported so that Kong initializes the embedded
// [format.Writer], see [format.Writer.BeforeApply].
type ResourceCmd struct {
	format.Writer `kong:"-"`
	format.Reader `kong:"-"`
	Name          string            `arg:"" completion-predictor:"client:resource_name" help:"Name of the resource to update."`
	Labels        map[string]string `name:"label" placeholder:"KEY=VALUE" help:"Label to add or overwrite on the resource. Can be specified multiple times."`
	RemoveLabels  []string          `name:"remove-label" placeholder:"KEY" help:"Label key to remove from the resource. Can be specified multiple times."`
}

// BeforeApply initializes Writer and Reader from the bound [format.IOStreams].
func (cmd *ResourceCmd) BeforeApply(streams format.IOStreams) error {
	return errors.Join(
		cmd.Writer.BeforeApply(streams),
		cmd.Reader.BeforeApply(streams),
	)
}

type updater struct {
	format.Writer
	format.Reader
	mg          resource.Managed
	client      *api.Client
	kind        string
	updateFunc  updateFunc
	forceUpdate bool
	// credentialsReset, if set, resets the credentials after the update.
	credentialsReset *CredentialsResetFlags
	// postUpdateMessage, if set, is printed as an info message after a
	// successful update.
	postUpdateMessage string

	labels       map[string]string
	removeLabels []string
}

type updateFunc func(current resource.Managed) error

func (cmd *ResourceCmd) newUpdater(
	client *api.Client,
	mg resource.Managed,
	kind string,
	f updateFunc,
) *updater {
	return &updater{
		Writer:       cmd.Writer,
		Reader:       cmd.Reader,
		client:       client,
		mg:           mg,
		kind:         kind,
		updateFunc:   f,
		labels:       cmd.Labels,
		removeLabels: cmd.RemoveLabels,
	}
}

func (u *updater) Update(ctx context.Context) error {
	if err := u.client.Get(ctx, api.ObjectName(u.mg), u.mg); err != nil {
		return err
	}

	if u.credentialsReset != nil {
		ok, err := u.credentialsReset.confirm(u)
		if err != nil {
			return err
		}
		if !ok {
			u.Failuref("", "%s update canceled", u.kind)
			return nil
		}
	}

	before, ok := u.mg.DeepCopyObject().(resource.Managed)
	if !ok {
		return fmt.Errorf("resource %T does not implement resource.Managed after deepcopy", u.mg)
	}

	if err := u.updateFunc(u.mg); err != nil {
		return err
	}

	if err := u.updateLabels(); err != nil {
		return err
	}

	changed, err := specChanged(before, u.mg)
	if err != nil {
		return err
	}
	changed = changed || !maps.Equal(before.GetLabels(), u.mg.GetLabels())
	switch {
	case changed || u.forceUpdate:
		if err := u.client.Update(ctx, u.mg); err != nil {
			return err
		}
		u.Successf("⬆️", "updated %s %q", u.kind, u.mg.GetName())
		if u.postUpdateMessage != "" {
			u.Infof("", "%s", u.postUpdateMessage)
		}
	case u.credentialsReset == nil:
		u.Infof("", "no changes made to %s %q", u.kind, u.mg.GetName())
	}

	if u.credentialsReset != nil {
		return u.credentialsReset.reset(ctx, u)
	}
	return nil
}

// updateLabels applies the label changes requested by the user.
func (u *updater) updateLabels() error {
	if len(u.labels) == 0 && len(u.removeLabels) == 0 {
		return nil
	}

	if err := cli.ValidateLabels(u.labels); err != nil {
		return err
	}

	labels := maps.Clone(u.mg.GetLabels())
	if labels == nil {
		labels = map[string]string{}
	}
	maps.Copy(labels, u.labels)
	for _, k := range u.removeLabels {
		delete(labels, k)
	}
	u.mg.SetLabels(labels)

	return nil
}

var specEqual = func() conversion.Equalities {
	eq := equality.Semantic.Copy()
	if err := eq.AddFunc(func(a, b infra.MachineType) bool {
		return a.Equal(b)
	}); err != nil {
		panic(err)
	}
	return eq
}()

func specChanged(before, after resource.Managed) (bool, error) {
	beforeSpec, err := specOf(before)
	if err != nil {
		return false, err
	}

	afterSpec, err := specOf(after)
	if err != nil {
		return false, err
	}

	return !specEqual.DeepEqual(beforeSpec, afterSpec), nil
}

func specOf(obj resource.Managed) (any, error) {
	v := reflect.ValueOf(obj)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return nil, fmt.Errorf("resource %T must be a non-nil pointer", obj)
	}

	spec := v.Elem().FieldByName("Spec")
	if !spec.IsValid() {
		return nil, fmt.Errorf("resource %T has no Spec field", obj)
	}

	return spec.Interface(), nil
}
