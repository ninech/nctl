package completion

import (
	"slices"
	"strings"

	"github.com/posener/complete"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// instanceDatabases completes database names from a database instance status.
type instanceDatabases struct {
	apiAccess
	gvk      schema.GroupVersionKind
	argFlags []string
}

func newInstanceDatabases(api apiAccess, gvk schema.GroupVersionKind) *instanceDatabases {
	return &instanceDatabases{apiAccess: api, gvk: gvk}
}

// withArgFlags implements [argFlagScoped].
func (d *instanceDatabases) withArgFlags(argFlags []string) complete.Predictor {
	scoped := *d
	scoped.argFlags = argFlags

	return &scoped
}

func (d *instanceDatabases) Predict(args complete.Args) []string {
	name := firstPositionalArg(args.Completed, d.argFlags)
	if name == "" {
		return nil
	}

	client, ok := d.connect()
	if !ok {
		return nil
	}

	ns, ok := d.namespace(client, args, d.gvk.Kind)
	if !ok {
		return nil
	}

	u := d.get(client, d.gvk, ns, name)
	if u == nil {
		return nil
	}

	databases, found, err := unstructured.NestedMap(u.Object, "status", "atProvider", "databases")
	if err != nil {
		d.log.Debug("the instance reports no readable databases", "kind", d.gvk.Kind, "name", name, "err", err)
		return nil
	}
	// An instance without any database yet is not an error.
	if !found {
		return nil
	}

	names := make([]string, 0, len(databases))
	for dbName := range databases {
		names = append(names, dbName)
	}
	return names
}

// firstPositionalArg returns the first positional argument in args.
func firstPositionalArg(args []string, argFlags []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		// Kong parses everything after "--" as positional.
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
		// A flag assigning its value needs no value token of its own.
		if !strings.Contains(arg, "=") && slices.Contains(argFlags, arg) {
			i++
		}
	}
	return ""
}
