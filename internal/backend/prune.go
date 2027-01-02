package backend

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/template"
)

type PruneKind string

const (
	PruneSandbox     PruneKind = "sandbox"
	PruneTar         PruneKind = "image tarball"
	PruneDockerImage PruneKind = "Docker image"
	PruneSbxImage    PruneKind = "sbx image"
	PruneMCP         PruneKind = "MCP server"
)

type PruneItem struct {
	Kind PruneKind
	// Sandbox is empty for an untagged image.
	Sandbox string
	Ref     string
	// Size is known for tarballs only.
	Size int64
	// NameOnly marks an item lid knows by its name, with no labelled Docker
	// image to back it.
	NameOnly bool
}

type PrunePlan struct {
	Items []PruneItem
	// Busy names were skipped because a 'lid start' may be building them.
	Busy []string
	// Unproven are stopped sandboxes nothing shows lid made.
	Unproven []string
	// Unchecked are stopped sandboxes whose images could not all be listed.
	Unchecked []string
	Warnings  []string
}

// pruneBusyFor is how long a tarball counts as a 'lid start' in progress.
const pruneBusyFor = time.Hour

const dockerLibrary = "docker.io/library/"

// A server's own name has no dash, so the last one ends the sandbox's name.
var registeredMCPRe = regexp.MustCompile(`^` + config.RegisteredMCPPrefix + `([a-z0-9](?:[a-z0-9-]*[a-z0-9])?)-([a-z0-9]+)$`)

// PlanPrune lists what sandboxes on this machine left behind. With full it
// also takes the stopped sandboxes lid made, and what goes with them.
func PlanPrune(h Host, full bool) (PrunePlan, error) {
	if _, err := h.lookPath("sbx"); err != nil {
		return PrunePlan{}, failure.New("sbx is not installed").WithFix("%s", sbxInstallFix("sbx"))
	}
	sandboxes, err := pruneSandboxStates(h)
	if err != nil {
		return PrunePlan{}, err
	}

	var plan PrunePlan
	warn := func(what, out string) {
		plan.Warnings = append(plan.Warnings, "skipping "+what+": "+firstLine(out))
	}
	sawImages := true
	sbxImages, out, err := sbxLidImages(h)
	if err != nil {
		sawImages = false
		warn("sbx's images, which it would not list", out)
	}
	servers, err := h.output([]string{"sbx", "mcp", "ls", "--quiet"})
	if err != nil {
		warn("MCP servers, which sbx would not list", servers)
		servers = ""
	}
	docker, out, err := dockerLidImages(h)
	if err != nil {
		sawImages = false
		warn("Docker's images, which it would not list", out)
	}

	busy := func(name string) bool {
		if !pruneBusy(name) {
			return false
		}
		if !slices.Contains(plan.Busy, name) {
			plan.Busy = append(plan.Busy, name)
		}
		return true
	}
	add := func(item PruneItem) {
		if item.Sandbox == "" || !busy(item.Sandbox) {
			plan.Items = append(plan.Items, item)
		}
	}

	gone := func(name string) bool {
		_, listed := sandboxes[name]
		return !listed
	}
	if full {
		removed := map[string]bool{}
		for _, name := range slices.Sorted(maps.Keys(sandboxes)) {
			switch {
			case !pruneStopped(sandboxes[name]) || busy(name):
			case sbxImages[name] != "" || docker.names[name]:
				removed[name] = true
				add(PruneItem{Kind: PruneSandbox, Sandbox: name, Ref: name, NameOnly: !docker.labelled[name]})
			case !sawImages:
				plan.Unchecked = append(plan.Unchecked, name)
			default:
				plan.Unproven = append(plan.Unproven, name)
			}
		}
		orphan := gone
		gone = func(name string) bool { return removed[name] || orphan(name) }
	}

	for _, item := range pruneTars() {
		add(item)
	}
	for _, item := range docker.items {
		add(item)
	}
	for _, name := range slices.Sorted(maps.Keys(sbxImages)) {
		if gone(name) {
			add(PruneItem{Kind: PruneSbxImage, Sandbox: name, Ref: sbxImages[name], NameOnly: !docker.labelled[name]})
		}
	}
	for _, line := range strings.Fields(servers) {
		if m := registeredMCPRe.FindStringSubmatch(line); m != nil && gone(m[1]) {
			add(PruneItem{Kind: PruneMCP, Sandbox: m[1], Ref: line})
		}
	}
	return plan, nil
}

// pruneSandboxStates maps each sandbox to its status. Anything short of a
// clear answer is an error: an empty map makes everything look left behind.
func pruneSandboxStates(h Host) (map[string]string, error) {
	out, err := h.output([]string{"sbx", "ls", "--json"})
	unclear := func() error {
		return failure.New("cannot list the sandboxes on this machine: %s", firstLine(out)).
			WithFix("check that 'sbx ls --json' runs, then try again; nothing was removed")
	}
	if err != nil {
		return nil, unclear()
	}
	if !strings.HasPrefix(jsonBody(out), "[") {
		return nil, unclear()
	}
	sandboxes, err := parseList[sbxSandbox](out, "sbx ls --json", "sandboxes")
	if err != nil {
		return nil, err
	}
	states := map[string]string{}
	for _, sandbox := range sandboxes {
		if sandbox.Name == "" {
			return nil, unclear()
		}
		states[sandbox.Name] = sandbox.Status
	}
	return states, nil
}

func pruneStopped(status string) bool { return strings.EqualFold(status, "stopped") }

func pruneBusy(name string) bool {
	info, err := os.Lstat(sbxTarPath(name))
	return err == nil && time.Since(info.ModTime()) < pruneBusyFor
}

func pruneTars() []PruneItem {
	paths, _ := filepath.Glob(sbxTarPath("*"))
	var items []PruneItem
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), sbxImageSuffix+".tar")
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || config.ValidateName(name) != nil {
			continue
		}
		items = append(items, PruneItem{Kind: PruneTar, Sandbox: name, Ref: path, Size: info.Size()})
	}
	return items
}

// lidImageSandbox names the sandbox an image was built for, or returns "" for
// an image that is not named the way lid names them.
func lidImageSandbox(repository, tag string) string {
	name, ok := strings.CutSuffix(strings.TrimPrefix(repository, dockerLibrary), sbxImageSuffix)
	if !ok || tag != "latest" || config.ValidateName(name) != nil {
		return ""
	}
	return name
}

// sbxLidImages maps each sandbox name to the image sbx keeps for it. On an
// error it also returns what sbx said.
func sbxLidImages(h Host) (map[string]string, string, error) {
	out, err := h.output([]string{"sbx", "template", "ls", "--json"})
	if err != nil {
		return nil, out, err
	}
	type sbxTemplate struct {
		Repository string `json:"repository"`
		Tag        string `json:"tag"`
	}
	list, err := parseList[sbxTemplate](out, "sbx template ls --json", "templates")
	if err != nil {
		return nil, err.Error(), err
	}
	images := map[string]string{}
	for _, image := range list {
		if name := lidImageSandbox(image.Repository, image.Tag); name != "" {
			images[name] = image.Repository + ":" + image.Tag
		}
	}
	return images, "", nil
}

type dockerImages struct {
	items []PruneItem
	// names are the sandboxes Docker has an image for, in use or not.
	names map[string]bool
	// labelled are those whose image carries lid's label for that name. An
	// image built FROM one of lid's inherits the label, with the wrong name.
	labelled map[string]bool
}

func dockerImageIDs(h Host, filters ...string) ([]string, string, error) {
	argv := []string{"docker", "image", "ls", "--no-trunc"}
	for _, filter := range filters {
		argv = append(argv, "--filter", filter)
	}
	out, err := h.output(append(argv, "--format", "{{.ID}}"))
	return strings.Fields(out), out, err
}

func untaggedLidImages(h Host) ([]string, string, error) {
	return dockerImageIDs(h, "label="+template.SandboxLabel, "dangling=true")
}

func dockerLidImages(h Host) (dockerImages, string, error) {
	tagged, err := h.output([]string{"docker", "image", "ls", "--no-trunc", "--format", "{{.Repository}}\t{{.Tag}}\t{{.ID}}"})
	if err != nil {
		return dockerImages{}, tagged, err
	}
	untagged, out, err := untaggedLidImages(h)
	if err != nil {
		return dockerImages{}, out, err
	}
	used, err := h.output([]string{"docker", "container", "ls", "--all", "--no-trunc", "--format", "{{.Image}}"})
	if err != nil {
		return dockerImages{}, used, err
	}

	containers := strings.Fields(used)
	found := dockerImages{names: map[string]bool{}, labelled: map[string]bool{}}
	for _, line := range strings.Split(tagged, "\n") {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) != 3 {
			continue
		}
		name := lidImageSandbox(fields[0], fields[1])
		if name == "" {
			continue
		}
		ids, out, err := dockerImageIDs(h, "label="+template.SandboxLabel+"="+name)
		if err != nil {
			return dockerImages{}, out, err
		}
		found.names[name] = true
		found.labelled[name] = slices.Contains(ids, fields[2])
		if ref := fields[0] + ":" + fields[1]; !imageInUse(containers, ref, fields[2]) {
			found.items = append(found.items, PruneItem{
				Kind: PruneDockerImage, Sandbox: name, Ref: ref, NameOnly: !found.labelled[name],
			})
		}
	}
	for _, id := range untagged {
		if strings.HasPrefix(id, "sha256:") && !imageInUse(containers, "", id) {
			found.items = append(found.items, PruneItem{Kind: PruneDockerImage, Ref: id})
		}
	}
	return found, "", nil
}

// imageInUse reports whether a container was made from the image. Docker shows
// the name it was made with, or the ID once that name has moved on.
func imageInUse(containers []string, ref, id string) bool {
	return slices.ContainsFunc(containers, func(used string) bool {
		name := strings.TrimPrefix(used, dockerLibrary)
		if ref != "" && (name == ref || name+":latest" == ref) {
			return true
		}
		short := strings.TrimPrefix(used, "sha256:")
		return len(short) >= 12 && strings.HasPrefix(strings.TrimPrefix(id, "sha256:"), short)
	})
}

// RunPrune removes what the plan lists and reports on each item. The question
// before it may have sat open for hours, so it looks at the machine again
// ahead of every removal. It returns how many items are still there.
func RunPrune(h Host, plan PrunePlan, report func(PruneItem, error)) int {
	failed := 0
	for _, item := range plan.Items {
		err := pruneItem(h, item)
		if err != nil {
			failed++
		}
		report(item, err)
	}
	return failed
}

func pruneItem(h Host, item PruneItem) error {
	if item.Sandbox != "" && pruneBusy(item.Sandbox) {
		return failure.New("'lid start' may be building %s", item.Sandbox)
	}
	switch item.Kind {
	case PruneSandbox, PruneSbxImage, PruneMCP:
		states, err := pruneSandboxStates(h)
		if err != nil {
			return err
		}
		status, listed := states[item.Sandbox]
		if item.Kind == PruneSandbox && !listed {
			return nil
		}
		if item.Kind == PruneSandbox && !pruneStopped(status) {
			return failure.New("the %s sandbox is no longer stopped", item.Sandbox)
		}
		if item.Kind != PruneSandbox && listed {
			return failure.New("the %s sandbox still exists", item.Sandbox)
		}
	}

	var argv []string
	switch item.Kind {
	case PruneTar:
		if err := os.Remove(item.Ref); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	case PruneSandbox:
		argv = []string{"sbx", "rm", "-f", item.Ref}
	case PruneDockerImage:
		if item.Sandbox == "" {
			untagged, out, err := untaggedLidImages(h)
			if err != nil {
				return failure.New("cannot check that it is still untagged: %s", firstLine(out))
			}
			if !slices.Contains(untagged, item.Ref) {
				return failure.New("it is gone or has a tag now")
			}
		}
		argv = []string{"docker", "image", "rm", item.Ref}
	case PruneSbxImage:
		argv = []string{"sbx", "template", "rm", "--force", item.Ref}
	case PruneMCP:
		argv = []string{"sbx", "mcp", "rm", "--force", item.Ref}
	default:
		return failure.New("lid does not know how to remove a %s", item.Kind)
	}
	if out, err := h.output(argv); err != nil {
		if why := firstLine(out); why != "" {
			return failure.New("%s", why)
		}
		return err
	}
	return nil
}
