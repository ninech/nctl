// Package get implements the get command.
package get

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/crossplane/crossplane-runtime/pkg/resource"
	"github.com/gobuffalo/flect"
	"github.com/liggitt/tabwriter"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/cli"
	"github.com/ninech/nctl/internal/flag"
	"github.com/ninech/nctl/internal/format"

	runtimeclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

type Cmd struct {
	output
	All                 allCmd                `cmd:"" name:"all" group:"get-general" help:"Get project content."`
	Clusters            clustersCmd           `cmd:"" group:"get-infra" aliases:"cluster,vcluster" api-resource:"kubernetesclusters" help:"Get Kubernetes Clusters."`
	APIServiceAccounts  apiServiceAccountsCmd `cmd:"" group:"get-access" name:"apiserviceaccounts" aliases:"asa" help:"Get API Service Accounts."`
	Projects            projectCmd            `cmd:"" group:"get-access" name:"projects" aliases:"proj" help:"Get Projects."`
	Applications        applicationsCmd       `cmd:"" group:"get-apps" name:"applications" aliases:"app,apps,application" help:"Get deplo.io Applications."`
	Builds              buildCmd              `cmd:"" group:"get-apps" name:"builds" aliases:"build" help:"Get deplo.io Builds."`
	Releases            releasesCmd           `cmd:"" group:"get-apps" name:"releases" aliases:"release" help:"Get deplo.io Releases."`
	ProjectConfig       configsCmd            `cmd:"" group:"get-apps" name:"project-config" aliases:"config,configs,project-configs" help:"Get deplo.io Project Configuration."`
	MySQL               mySQLCmd              `cmd:"" group:"get-storage" name:"mysql" help:"Get MySQL instances."`
	MySQLDatabases      mysqlDatabaseCmd      `cmd:"" group:"get-storage" name:"mysqldatabases" aliases:"mysqldatabase" help:"Get MySQL databases."`
	OpenSearch          openSearchCmd         `cmd:"" group:"get-storage" name:"opensearch" aliases:"os" help:"Get OpenSearch clusters."`
	Postgres            postgresCmd           `cmd:"" group:"get-storage" name:"postgres" help:"Get PostgreSQL instances."`
	PostgresDatabases   postgresDatabaseCmd   `cmd:"" group:"get-storage" name:"postgresdatabases" aliases:"postgresdatabase" help:"Get PostgreSQL databases."`
	KeyValueStore       keyValueStoreCmd      `cmd:"" group:"get-storage" name:"keyvaluestore" aliases:"kvs" help:"Get KeyValueStore instances."`
	CloudVirtualMachine cloudVMCmd            `cmd:"" group:"get-infra" name:"cloudvirtualmachine" aliases:"cloudvm" help:"Get a CloudVM."`
	ServiceConnection   serviceConnectionCmd  `cmd:"" group:"get-network" name:"serviceconnection" aliases:"sc,serviceconnections" help:"Get a ServiceConnection."`
	StaticEgress        staticEgressCmd       `cmd:"" group:"get-network" name:"staticegress" aliases:"se,staticegresses" help:"Get StaticEgress resources."`
	Bucket              bucketCmd             `cmd:"" group:"get-storage" name:"bucket" help:"Get Bucket instances."`
	BucketUser          bucketUserCmd         `cmd:"" group:"get-storage" name:"bucketuser" aliases:"bu" help:"Get BucketUser instances."`
	Grafana             grafanaCmd            `cmd:"" group:"get-observability" name:"grafana" help:"Get Grafana instances."`
}

type output struct {
	format.Writer `kong:"-"`
	Format        outputFormat  `help:"Configures list output. ${enum}" name:"output" short:"o" enum:"full,no-header,contexts,yaml,stats,json" default:"full"`
	AllProjects   bool          `help:"apply the get over all projects." short:"A" xor:"watch"`
	AllNamespaces bool          `help:"apply the get over all namespaces." hidden:"" xor:"watch"`
	Watch         bool          `help:"Watch resource(s) for changes and print the updated resource." short:"w" xor:"watch"`
	Selector      flag.Selector `help:"Label selector to filter on, supports '=', '==', '!=', 'in', 'notin' and 'exists' (e.g. -l key1=value1,key2=value2)." short:"l" placeholder:"SELECTOR" completion-predictor:"client:label_selector"`
	tabWriter     *tabwriter.Writer
}

// ResourceCmd is the shared base for the get sub-commands that take a single
// resource name.
//
// It has to be exported so that Kong initializes the embedded
// [format.Writer], see [format.Writer.BeforeApply].
type ResourceCmd struct {
	format.Writer `kong:"-"`
	Name          string `arg:"" completion-predictor:"client:resource_name" help:"Name of the resource to get. If omitted all in the project will be listed." default:""`
}

type outputFormat string

const (
	full     outputFormat = "full"
	noHeader outputFormat = "no-header"
	contexts outputFormat = "contexts"
	yamlOut  outputFormat = "yaml"
	stats    outputFormat = "stats"
	jsonOut  outputFormat = "json"
	noneText              = "<none>"
)

// BeforeApply is called by Kong before parsing to initialize the output.
func (cmd *Cmd) BeforeApply(streams format.IOStreams) error {
	if err := cmd.output.BeforeApply(streams); err != nil {
		return err
	}

	if cmd.tabWriter == nil {
		cmd.tabWriter = tabwriter.NewWriter(streams.Out, 0, 0, 2, ' ', tabwriter.RememberWidths)
	}

	return nil
}

// WithAllProjects is a test option that sets AllProjects to true.
func WithAllProjects() func(*Cmd) {
	return func(cmd *Cmd) { cmd.AllProjects = true }
}

// WithWatch is a test option that sets Watch to true.
func WithWatch() func(*Cmd) {
	return func(cmd *Cmd) { cmd.Watch = true }
}

// listPrinter needs to be implemented by all resources.
type listPrinter interface {
	print(context.Context, *api.Client, runtimeclient.ObjectList, *output) error
	list() runtimeclient.ObjectList
}

func (cmd *Cmd) listPrint(ctx context.Context, client *api.Client, lp listPrinter, opts ...api.ListOpt) error {
	if cmd.AllProjects {
		opts = append(opts, api.AllProjects())
	}
	if cmd.AllNamespaces {
		opts = append(opts, api.AllNamespaces())
	}
	if !cmd.Selector.Empty() {
		opts = append(opts, api.MatchLabelSelector(cmd.Selector.Selector))
	}
	if cmd.Watch {
		opts = append(opts, api.Watch(func(list runtimeclient.ObjectList) error {
			return lp.print(ctx, client, list, &cmd.output)
		}))
	}
	list := lp.list()
	if err := client.ListObjects(ctx, list, opts...); err != nil {
		return err
	}
	if cmd.Watch {
		return nil
	}
	return lp.print(ctx, client, list, &cmd.output)
}

// selectorListOptions returns the client list options for the label selector
// given by the user, for commands which list without [Cmd.listPrint].
func (out *output) selectorListOptions() []runtimeclient.ListOption {
	if out.Selector.Empty() {
		return nil
	}
	return []runtimeclient.ListOption{api.MatchingLabelsSelector{Selector: out.Selector.Selector}}
}

// writeHeader writes the header row, prepending the always shown project
func (out *output) writeHeader(headings ...string) {
	// don't write header if watch is enabled and RememberedWidths is not empty,
	// as it means we have already printed the header.
	if out.Watch && len(out.tabWriter.RememberedWidths()) != 0 {
		return
	}
	out.writeTabRow("PROJECT", headings...)
}

// writeTabRow writes a row to w, prepending the passed project
func (out *output) writeTabRow(project string, row ...string) {
	if project == "" {
		// if the project is empty, the content should just be a "tab"
		// so that the structure will be contained
		project = "\t"
	}
	row = append([]string{project}, row...)

	switch length := len(row); length {
	case 0:
		break
	case 1:
		fmt.Fprintf(out.tabWriter, "%s\n", row[0])
	default:
		fmt.Fprintf(out.tabWriter, "%s", row[0])
		for _, r := range row[1:] {
			fmt.Fprintf(out.tabWriter, "\t%s", r)
		}
		fmt.Fprint(out.tabWriter, "\n")
	}
}

func (out *output) notFound(kind, project string) error {
	switch out.Format {
	case jsonOut:
		out.Printf("[]")
		return nil
	case yamlOut:
		return nil
	}

	pluralKind := flect.Pluralize(kind)
	err := cli.ErrorWithContext(fmt.Errorf("no %q found", pluralKind)).
		WithExitCode(cli.ExitOK)

	if out.AllProjects {
		return err
	}

	if project != "" {
		err = err.
			WithContext("Project", project).
			WithSuggestions(fmt.Sprintf("List all %s in your organization: %s", pluralKind, cli.GetCmd(pluralKind, "--all-projects")))
	}

	return err
}

func connectionSecret(ctx context.Context, client *api.Client, key string, mg resource.Managed) (string, error) {
	secrets, err := client.ConnectionSecretData(ctx, mg)
	if err != nil {
		return "", fmt.Errorf("unable to get connection secret: %w", err)
	}

	content, ok := secrets[key]
	if !ok {
		return "", fmt.Errorf("secret %s has no key %s", mg.GetName(), key)
	}

	return string(content), nil
}

func (cmd *ResourceCmd) printSecret(
	ctx context.Context,
	client *api.Client,
	mg resource.Managed,
	out *output,
	field func(string, string) string,
) error {
	secrets, err := client.ConnectionSecretData(ctx, mg)
	if err != nil {
		return err
	}

	for k, v := range secrets {
		out.Println(field(k, string(v)))
	}

	return nil
}

func (cmd *ResourceCmd) printCredentials(
	ctx context.Context,
	client *api.Client,
	mg resource.Managed,
	out *output,
	filter func(key string) bool,
) error {
	data, err := client.ConnectionSecretData(ctx, mg)
	if err != nil {
		return err
	}
	stringData := map[string]string{}
	for k, v := range data {
		if filter != nil && filter(k) {
			continue
		}
		stringData[k] = string(v)
	}

	switch out.Format {
	case full:
		out.writeTabRow("KEY", "VALUE")
		fallthrough
	case noHeader:
		for _, key := range slices.Sorted(maps.Keys(stringData)) {
			out.writeTabRow(key, stringData[key])
		}
		return out.tabWriter.Flush()
	case yamlOut:
		b, err := yaml.Marshal(stringData)
		if err != nil {
			return err
		}
		out.Printf("%s", string(b))
	case jsonOut:
		b, err := json.MarshalIndent(stringData, "", "  ")
		if err != nil {
			return err
		}
		out.Printf("%s\n", string(b))
	}
	return nil
}
