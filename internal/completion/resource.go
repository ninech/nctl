package completion

import (
	"github.com/ninech/nctl/internal/apiresource"
	"github.com/posener/complete"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// resourcePredictor completes the names of a single API resource by querying
// the API.
type resourcePredictor struct {
	apiAccess

	// resource is the name of the API resource to list. It is bound to the
	// command being completed while the completion tree is built, see
	// [bindResourceNames].
	resource string
	// knownGVK lists that kind instead of resolving resource, for
	// predictors registered for a fixed kind rather than for a command.
	knownGVK *schema.GroupVersionKind
}

// newResourceName returns a predictor for the named API resource.
func newResourceName(api apiAccess, resource string) *resourcePredictor {
	return &resourcePredictor{apiAccess: api, resource: resource}
}

// newResourceNameWithKind returns a predictor for a specific resource kind.
func newResourceNameWithKind(api apiAccess, gvk schema.GroupVersionKind) *resourcePredictor {
	return &resourcePredictor{apiAccess: api, knownGVK: new(gvk)}
}

func (r *resourcePredictor) Predict(args complete.Args) []string {
	client, ok := r.connect()
	if !ok {
		return nil
	}

	var gvk schema.GroupVersionKind
	if r.knownGVK != nil {
		gvk = *r.knownGVK
	} else {
		var err error
		if gvk, err = apiresource.FindListKind(client.Scheme(), r.resource); err != nil {
			r.log.Debug("cannot resolve the resource", "err", err)
			return nil
		}
	}

	items := r.list(client, args, gvk)
	names := make([]string, 0, len(items))
	for _, res := range items {
		names = append(names, res.GetName())
	}

	return names
}
