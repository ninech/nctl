package api

import (
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/labels"
	runtimeclient "sigs.k8s.io/controller-runtime/pkg/client"
)

func TestLabelSelectorCombines(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	sel, err := labels.Parse("env=prod")
	is.NoError(err)

	for name, opts := range map[string][]runtimeclient.ListOption{
		"selector last":  {runtimeclient.MatchingLabels{"app": "foo"}, MatchingLabelsSelector{Selector: sel}},
		"selector first": {MatchingLabelsSelector{Selector: sel}, runtimeclient.MatchingLabels{"app": "foo"}},
	} {
		t.Run(name, func(t *testing.T) {
			listOpts := &runtimeclient.ListOptions{}
			listOpts.ApplyOptions(opts)
			is.True(listOpts.LabelSelector.Matches(labels.Set{"app": "foo", "env": "prod"}))
			is.False(listOpts.LabelSelector.Matches(labels.Set{"app": "bar", "env": "prod"}))
			is.False(listOpts.LabelSelector.Matches(labels.Set{"app": "foo", "env": "dev"}))
		})
	}
}

func TestLabelSelectorNothing(t *testing.T) {
	t.Parallel()

	listOpts := &runtimeclient.ListOptions{}
	listOpts.ApplyOptions([]runtimeclient.ListOption{
		runtimeclient.MatchingLabels{"app": "foo"},
		MatchingLabelsSelector{Selector: labels.Nothing()},
	})
	require.False(t, listOpts.LabelSelector.Matches(labels.Set{"app": "foo"}))
}

func TestLabelSelectorNil(t *testing.T) {
	t.Parallel()

	listOpts := &runtimeclient.ListOptions{}
	listOpts.ApplyOptions([]runtimeclient.ListOption{MatchingLabelsSelector{}})
	require.Nil(t, listOpts.LabelSelector)
}
