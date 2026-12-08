package completion

import (
	"maps"
	"slices"

	apps "github.com/ninech/apis/apps/v1alpha1"
	"github.com/ninech/nctl/internal/apiresource"
	"github.com/posener/complete"
)

// labelSelector completes "key=value" selectors from the labels of all
// resources of the subcommand on the command line.
//
// It completes whole terms, as posener/complete stops completing the flag once
// the word contains "=".
type labelSelector struct {
	apiAccess
	subcommands map[string]string
	argFlags    []string
}

func newLabelSelector(api apiAccess) *labelSelector {
	return &labelSelector{apiAccess: api}
}

// withSubcommands implements [subcommandScoped].
func (s *labelSelector) withSubcommands(resources map[string]string) complete.Predictor {
	scoped := *s
	scoped.subcommands = resources

	return &scoped
}

// withArgFlags implements [argFlagScoped].
func (s *labelSelector) withArgFlags(argFlags []string) complete.Predictor {
	scoped := *s
	scoped.argFlags = argFlags

	return &scoped
}

func (s *labelSelector) Predict(args complete.Args) []string {
	subcommand := firstPositionalArg(args.Completed, s.argFlags)
	resource, ok := s.subcommands[subcommand]
	if !ok {
		s.log.Debug("the command line names no subcommand", "subcommand", subcommand)
		return nil
	}

	client, ok := s.connect()
	if !ok {
		return nil
	}

	gvk, err := apiresource.FindListKind(client.Scheme(), resource)
	if err != nil {
		s.log.Debug("cannot resolve the resource", "err", err)
		return nil
	}

	terms := map[string]struct{}{}
	for _, res := range s.list(client, args, gvk) {
		for key, value := range res.GetLabels() {
			terms[key+"="+value] = struct{}{}
		}
	}

	return slices.Sorted(maps.Keys(terms))
}

// labelRemoval completes the removal form "key-" of the labels on the
// resource named on the command line.
type labelRemoval struct {
	apiAccess
	resource string
	argFlags []string
}

func newLabelRemoval(api apiAccess) *labelRemoval {
	return &labelRemoval{apiAccess: api}
}

// withResource implements [resourceScoped].
func (r *labelRemoval) withResource(resource string) complete.Predictor {
	scoped := *r
	scoped.resource = resource

	return &scoped
}

// withArgFlags implements [argFlagScoped].
func (r *labelRemoval) withArgFlags(argFlags []string) complete.Predictor {
	scoped := *r
	scoped.argFlags = argFlags

	return &scoped
}

func (r *labelRemoval) Predict(args complete.Args) []string {
	client, ok := r.connect()
	if !ok {
		return nil
	}

	gvk, err := apiresource.FindKind(client.Scheme(), r.resource)
	if err != nil {
		r.log.Debug("cannot resolve the resource", "err", err)
		return nil
	}

	ns, ok := r.namespace(client, args, gvk.Kind)
	if !ok {
		return nil
	}

	// A project config takes no name argument; it is named after its project.
	name := ns
	if gvk.Kind != apps.ProjectConfigKind {
		name = firstPositionalArg(args.Completed, r.argFlags)
	}
	if name == "" {
		r.log.Debug("the command line names no resource", "kind", gvk.Kind)
		return nil
	}

	u := r.get(client, gvk, ns, name)
	if u == nil {
		return nil
	}

	keys := slices.Sorted(maps.Keys(u.GetLabels()))
	removals := make([]string, 0, len(keys))
	for _, key := range keys {
		removals = append(removals, key+"-")
	}

	return removals
}
