package completion

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/alecthomas/kong"
	kongcompletion "github.com/jotaen/kong-completion"
	"github.com/ninech/nctl/internal/apiresource"
	"github.com/posener/complete"
)

const predictorTag = "completion-predictor"

// unboundResourceName stands in for [ResourceName] while the completion tree
// is built, until [bindResourceNames] replaces it with a predictor bound to
// the API resource of its command. Reaching it means a command was not bound.
type unboundResourceName struct {
	log *slog.Logger
}

func (u unboundResourceName) Predict(complete.Args) []string {
	u.log.Debug("no API resource is bound to the command")
	return nil
}

// walkCommands calls bind for every command of the completion tree, paired with the Kong node it was built from.
func walkCommands(cmd complete.Command, node *kong.Node, bind func(complete.Command, *kong.Node) error) error {
	if node == nil {
		return nil
	}
	if err := bind(cmd, node); err != nil {
		return err
	}

	for _, child := range node.Children {
		if child == nil || child.Type != kong.CommandNode {
			continue
		}
		// Commands excluded from completion have no node in the tree.
		sub, ok := cmd.Sub[child.Name]
		if !ok {
			continue
		}
		if err := walkCommands(sub, child, bind); err != nil {
			return err
		}
	}

	return nil
}

// bindResourceNames replaces [ResourceName] placeholders with predictors bound to each command's API resource.
//
// posener/complete re-slices args during traversal but leaves LastCompleted pointing to the end of the line,
// meaning trailing flags shadow the command.
// Binding upfront resolves the resource and any command aliases during tree build.
func bindResourceNames(cmd complete.Command, node *kong.Node, bind func(resource string) complete.Predictor) error {
	return walkCommands(cmd, node, func(cmd complete.Command, node *kong.Node) error {
		return bindNodeResourceName(cmd, node, bind)
	})
}

func bindNodeResourceName(cmd complete.Command, node *kong.Node, bind func(resource string) complete.Predictor) error {
	for i, positional := range node.Positional {
		if positional == nil || positional.Tag == nil ||
			positional.Tag.Get(predictorTag) != ResourceName {
			continue
		}
		// kong-completion predicts positional arguments by their position,
		// so the predictors are in the order the command declares them.
		predictors, ok := cmd.Args.(*kongcompletion.PositionalPredictor)
		if !ok || i >= len(predictors.Predictors) {
			return fmt.Errorf("the command %q completes no argument in position %d",
				strings.TrimSpace(node.Path()), i)
		}
		predictors.Predictors[i] = bind(apiresource.OfCommand(node))
	}

	return nil
}

type argFlagScoped interface {
	complete.Predictor
	withArgFlags(argFlags []string) complete.Predictor
}

// bindArgFlags hands every [argFlagScoped] flag predictor the value taking flags of the command it completes.
// kong-completion collects them per command, including the flags inherited from parent commands.
func bindArgFlags(cmd complete.Command, node *kong.Node) error {
	return walkCommands(cmd, node, bindNodeArgFlags)
}

func bindNodeArgFlags(cmd complete.Command, node *kong.Node) error {
	for _, flag := range node.Flags {
		if flag == nil {
			continue
		}
		for _, name := range flagNames(flag) {
			// Flags hidden from completion have no predictor in the tree.
			scoped, ok := cmd.GlobalFlags[name].(argFlagScoped)
			if !ok {
				continue
			}
			predictors, ok := cmd.Args.(*kongcompletion.PositionalPredictor)
			if !ok {
				return fmt.Errorf("the command %q completes no argument, leaving the flags of %q unknown",
					strings.TrimSpace(node.Path()), name)
			}
			cmd.GlobalFlags[name] = scoped.withArgFlags(predictors.ArgFlags)
		}
	}

	return nil
}

// resourceScoped is a flag predictor completing the API resource of the
// command declaring its flag.
type resourceScoped interface {
	complete.Predictor
	withResource(resource string) complete.Predictor
}

// subcommandScoped is a flag predictor completing the API resource of a
// subcommand of the command declaring its flag, such as the selector of get.
//
// posener/complete falls back to the flags of the parent command, handing them
// the command line from the subcommand on, so the predictor reads the
// subcommand off it.
type subcommandScoped interface {
	complete.Predictor
	// withSubcommands binds the API resources of the subcommands, by name and alias.
	withSubcommands(resources map[string]string) complete.Predictor
}

// bindResourceFlags binds every [resourceScoped] and [subcommandScoped] flag
// predictor to the API resources of the command declaring its flag.
func bindResourceFlags(cmd complete.Command, node *kong.Node) error {
	return walkCommands(cmd, node, func(cmd complete.Command, node *kong.Node) error {
		for name, predictor := range cmd.GlobalFlags {
			switch scoped := predictor.(type) {
			case resourceScoped:
				cmd.GlobalFlags[name] = scoped.withResource(apiresource.OfCommand(node))
			case subcommandScoped:
				cmd.GlobalFlags[name] = scoped.withSubcommands(subcommandResources(node))
			}
		}

		return nil
	})
}

// subcommandResources returns the API resource of every subcommand of node, by name and alias.
func subcommandResources(node *kong.Node) map[string]string {
	resources := map[string]string{}
	for _, child := range node.Children {
		if child == nil || child.Type != kong.CommandNode {
			continue
		}
		resource := apiresource.OfCommand(child)
		resources[child.Name] = resource
		for _, alias := range child.Aliases {
			resources[alias] = resource
		}
	}

	return resources
}
