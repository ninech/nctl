package api

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	management "github.com/ninech/apis/management/v1alpha1"
	"github.com/ninech/nctl/internal/cli"
	"golang.org/x/sync/errgroup"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/conversion"
	"k8s.io/apimachinery/pkg/labels"
	runtimeclient "sigs.k8s.io/controller-runtime/pkg/client"
)

type ListOpts struct {
	clientListOptions []runtimeclient.ListOption
	searchForName     string
	allProjects       bool
	allNamespaces     bool
	watch             bool
	watchFunc         WatchFunc
}

type ListOpt func(opts *ListOpts)

func MatchName(name string) ListOpt {
	return func(cmd *ListOpts) {
		if len(name) == 0 {
			cmd.searchForName = ""
			return
		}
		cmd.clientListOptions = append(cmd.clientListOptions, runtimeclient.MatchingFields{"metadata.name": name})
		cmd.searchForName = name
	}
}

func MatchLabel(k, v string) ListOpt {
	return func(cmd *ListOpts) {
		cmd.clientListOptions = append(cmd.clientListOptions, runtimeclient.MatchingLabels{k: v})
	}
}

// MatchLabelSelector filters the listed objects by the given label selector.
// It is combined with other label filters, e.g. [MatchLabel].
func MatchLabelSelector(selector labels.Selector) ListOpt {
	return func(cmd *ListOpts) {
		cmd.clientListOptions = append(cmd.clientListOptions, MatchingLabelsSelector{Selector: selector})
	}
}

// MatchingLabelsSelector is a [runtimeclient.ListOption] which, unlike
// [runtimeclient.MatchingLabelsSelector], does not replace an already set
// label selector but requires both to match.
type MatchingLabelsSelector struct {
	labels.Selector
}

// ApplyToList implements [runtimeclient.ListOption].
func (s MatchingLabelsSelector) ApplyToList(opts *runtimeclient.ListOptions) {
	if s.Selector == nil {
		return
	}
	if opts.LabelSelector == nil {
		opts.LabelSelector = s.Selector
		return
	}
	reqs, selectable := s.Requirements()
	if !selectable {
		// e.g. labels.Nothing(), which has no requirements to add but must
		// still match nothing when combined.
		opts.LabelSelector = s.Selector
		return
	}
	opts.LabelSelector = opts.LabelSelector.Add(reqs...)
}

func AllProjects() ListOpt {
	return func(cmd *ListOpts) {
		cmd.allProjects = true
	}
}

func AllNamespaces() ListOpt {
	return func(cmd *ListOpts) {
		cmd.allNamespaces = true
	}
}

func Watch(f WatchFunc) ListOpt {
	return func(opt *ListOpts) {
		opt.watch = true
		opt.watchFunc = f
	}
}

func (opts *ListOpts) namedResourceNotFound(project string, foundInProjects ...string) error {
	if opts.allProjects {
		return cli.ErrorWithContext(fmt.Errorf("resource %q was not found in any project", opts.searchForName)).
			WithExitCode(cli.ExitUsageError).
			WithSuggestions("Verify the resource name is correct")
	}

	if len(foundInProjects) > 0 {
		return cli.ErrorWithContext(fmt.Errorf(
			"resource %q was not found in project %q, but was found in: %s",
			opts.searchForName, project, strings.Join(foundInProjects, ", "),
		)).
			WithExitCode(cli.ExitUsageError).
			WithContext("Project", project).
			WithAvailable(foundInProjects...).
			WithSuggestions("Use --project=<project> to specify a different project")
	}

	return cli.ErrorWithContext(fmt.Errorf("resource %q was not found in project %q", opts.searchForName, project)).
		WithExitCode(cli.ExitUsageError).
		WithContext("Project", project)
}

// ListObjects lists objects in the current client project with some
// ux-improvements like hinting when a resource has been found in a different
// project of the same organization.
func (c *Client) ListObjects(ctx context.Context, list runtimeclient.ObjectList, options ...ListOpt) error {
	opts := &ListOpts{}
	for _, opt := range options {
		opt(opts)
	}

	if opts.watch {
		return c.watch(ctx, list, options...)
	}

	if opts.allNamespaces {
		if err := c.List(ctx, list, opts.clientListOptions...); err != nil {
			return fmt.Errorf("error when listing across all namespaces: %w", err)
		}
		return nil
	}

	items, err := itemsFromObjectList(list)
	if err != nil {
		return err
	}

	if !opts.allProjects {
		// here a special logic applies. We are searching in the
		// current set project. If we are searching for a specific
		// named object and did not find it in the current set project,
		// we are searching in all projects for it. If we found it in
		// another project, we return an error saying that we found the
		// named object somewhere else.

		opts.clientListOptions = append(opts.clientListOptions, runtimeclient.InNamespace(c.Project))
		if err := c.List(ctx, list, opts.clientListOptions...); err != nil {
			return err
		}
		// if we did not search for a specific named object or we
		// actually found the object we were searching for in the
		// current project, we can stop here. If we were not able to
		// find it, we need to search in all projects for it.
		if opts.searchForName == "" || items.Len() > 0 {
			return nil
		}
	}
	// we want to search in all projects, so we need to get them first...
	projects, err := c.Projects(ctx, "")
	if err != nil {
		return fmt.Errorf("error when searching for projects: %w", err)
	}

	type ProjectItems struct {
		projectName string
		items       reflect.Value
	}

	projectsSize := len(projects)

	wg := errgroup.Group{}
	ch := make(chan ProjectItems, projectsSize)

	for _, proj := range projects {
		wg.Go(func() error {
			tempOpts := slices.Clone(opts.clientListOptions)
			tempList := reflect.New(reflect.TypeOf(list).Elem()).Interface().(runtimeclient.ObjectList)
			tempList.GetObjectKind().SetGroupVersionKind(list.GetObjectKind().GroupVersionKind())
			if err := c.List(ctx, tempList, append(tempOpts, runtimeclient.InNamespace(proj.Name))...); err != nil {
				return fmt.Errorf("error when searching in project %s: %w", proj.Name, err)
			}

			tempListItems := reflect.ValueOf(tempList).Elem().FieldByName("Items")
			ch <- ProjectItems{projectName: proj.Name, items: tempListItems}

			return nil
		})
	}

	if err := wg.Wait(); err != nil {
		return err
	}
	close(ch)

	// Collect and sort by project name
	collected := make([]ProjectItems, 0, projectsSize)
	for pi := range ch {
		collected = append(collected, pi)
	}

	slices.SortFunc(collected, func(i, j ProjectItems) int {
		return cmp.Compare(i.projectName, j.projectName)
	})

	for _, pi := range collected {
		for i := range pi.items.Len() {
			items.Set(reflect.Append(items, pi.items.Index(i)))
		}
	}

	// If the user did not search for a specific named resource we can already
	// quit as this case should not throw an error if no item could be found.
	if opts.searchForName == "" {
		return nil
	}

	// we can now be sure that the user searched for a named object in
	// either the current project or in all projects.
	if items.Len() == 0 {
		// we did not find the named object in any project. We return
		// an error here so that the command can be exited with a
		// non-zero code.
		return opts.namedResourceNotFound(c.Project)
	}
	// if the user searched in all projects for a specific resource and
	// something was found, we can already return with no error.
	if opts.allProjects {
		return nil
	}
	// we found the named object at least in one different project,
	// so we return a hint to the user to search in these projects
	var identifiedProjects []string
	for i := range items.Len() {
		// the "Items" field of a list type is a slice of types and not
		// a slice of pointer types (e.g. "[]corev1.Pod" and not
		// "[]*corev1.Pod"), but the clientruntime.Object interface is
		// implemented on pointer types (e.g. *corev1.Pod). So we need
		// to convert.
		if !items.Index(i).CanAddr() {
			// if the type of the "Items" slice is a pointer type
			// already, something is odd as this normally isn't the
			// case. We ignore the item in this case.
			continue
		}
		obj, isRuntimeClientObj := items.Index(i).Addr().Interface().(runtimeclient.Object)
		if !isRuntimeClientObj {
			// very unlikely case: the items of the list did not
			// implement runtimeclient.Object. As we can not get
			// the project of the object, we just ignore it.
			continue
		}
		identifiedProjects = append(identifiedProjects, obj.GetNamespace())
	}

	return opts.namedResourceNotFound(c.Project, identifiedProjects...)
}

// Projects returns either all existing Projects or only the specific project
// identified by the "onlyName" parameter
func (c *Client) Projects(ctx context.Context, onlyName string, listOpts ...runtimeclient.ListOption) ([]management.Project, error) {
	org, err := c.Organization()
	if err != nil {
		return nil, err
	}
	opts := []runtimeclient.ListOption{
		runtimeclient.InNamespace(org),
	}
	if onlyName != "" {
		opts = append(opts, runtimeclient.MatchingFields(
			map[string]string{"metadata.name": onlyName},
		))
	}
	opts = append(opts, listOpts...)

	projectList := &management.ProjectList{}
	if err := c.List(
		ctx,
		projectList,
		opts...,
	); err != nil {
		return nil, err
	}
	return projectList.Items, nil
}

func itemsFromObjectList(list runtimeclient.ObjectList) (reflect.Value, error) {
	// we need a bit of reflection code from the apimachinery package as the
	// ObjectList interface provides no way to get or set the list items
	// directly. We need to get a pointer to the items field of the list and
	// turn it into a reflect value so that we can change the items in case we
	// want to search in all projects.
	itemsPtr, err := meta.GetItemsPtr(list)
	if err != nil {
		return reflect.Value{}, err
	}
	return conversion.EnforcePtr(itemsPtr)
}
