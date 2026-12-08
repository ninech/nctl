package completion

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/alecthomas/kong"
	management "github.com/ninech/apis/management/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/posener/complete"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	runtimeclient "sigs.k8s.io/controller-runtime/pkg/client"
)

// apiTimeout limits API requests during shell completion to prevent hanging.
const apiTimeout = 5 * time.Second

const apiClusterFlag = "api-cluster"

// clientFunc lazily returns an API client for completion predictors.
type clientFunc func() (*api.Client, error)

// newClient creates an API client configured for shell completion using a static token.
// The tokens and client secrets of the login are kept in creds.
func newClient(ctx context.Context, apiCluster string, creds api.Credentials) (*api.Client, error) {
	c, err := api.New(ctx, apiCluster, "", api.WithCredentials(creds), api.StaticToken())
	if err != nil {
		return nil, fmt.Errorf("cannot create an API client for the cluster %q: %w", apiCluster, err)
	}

	return c, nil
}

// apiCluster resolves the cluster context for the command line being completed
// (flag > env > default). This runs before Kong parses flags.
func apiCluster(parser *kong.Kong) string {
	flag := findFlag(parser, apiClusterFlag)
	if flag == nil {
		return ""
	}

	// The command line is only available through the environment, as
	// posener/complete consumes the arguments while matching subcommands.
	if cluster := flagValue(argsFromENV(), flagNames(flag)...); cluster != "" {
		return cluster
	}

	for _, env := range flag.Tag.Envs {
		if cluster := os.Getenv(env); cluster != "" {
			return cluster
		}
	}

	return flag.Default
}

// apiAccess is what the predictors need to query the API. Its methods log
// their failures instead of returning them, as a predictor can only predict
// nothing.
type apiAccess struct {
	log     *slog.Logger
	client  clientFunc
	project projectFinder
}

// connect returns the API client, or false if it cannot be created.
func (a apiAccess) connect() (*api.Client, bool) {
	client, err := a.client()
	if err != nil {
		a.log.Debug("cannot create the API client", "err", err)
		return nil, false
	}

	return client, true
}

// projectKinds are the kinds, single and list, of projects.
var projectKinds = []string{
	reflect.TypeFor[management.Project]().Name(),
	reflect.TypeFor[management.ProjectList]().Name(),
}

// namespace returns the namespace holding the resources of kind for the
// command line in args, or false if it cannot be determined.
func (a apiAccess) namespace(client *api.Client, args complete.Args, kind string) (string, bool) {
	// Projects are scoped to the organization namespace.
	if slices.Contains(projectKinds, kind) {
		org, err := client.Organization()
		if err != nil {
			a.log.Debug("cannot determine the organization", "err", err)
			return "", false
		}
		return org, true
	}

	p, incomplete := a.project.find(args)
	if incomplete {
		a.log.Debug("the project flag has no value yet")
		return "", false
	}
	if p != "" {
		return p, true
	}

	return client.Project, true
}

// list returns the resources of the list kind gvk for the command line in
// args, or nil if they cannot be listed.
func (a apiAccess) list(client *api.Client, args complete.Args, gvk schema.GroupVersionKind) []unstructured.Unstructured {
	ns, ok := a.namespace(client, args, gvk.Kind)
	if !ok {
		return nil
	}

	u := &unstructured.UnstructuredList{}
	u.SetGroupVersionKind(gvk)

	ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
	defer cancel()

	if err := client.List(ctx, u, runtimeclient.InNamespace(ns)); err != nil {
		a.log.Debug("cannot list resources", "kind", gvk.Kind, "project", ns, "err", err)
		return nil
	}

	return u.Items
}

// get returns the named resource, or nil if it cannot be read.
func (a apiAccess) get(client *api.Client, gvk schema.GroupVersionKind, ns, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(gvk)

	ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
	defer cancel()

	if err := client.Get(ctx, types.NamespacedName{Name: name, Namespace: ns}, u); err != nil {
		a.log.Debug("cannot get the resource", "kind", gvk.Kind, "name", name, "project", ns, "err", err)
		return nil
	}

	return u
}
