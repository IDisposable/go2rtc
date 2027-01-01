// Command upstream lists what AlexxIT/go2rtc has and this fork does not, in a
// short form, and keeps the decisions. Run it in the root of the repository:
//
//	go run ./scripts/upstream                          new commits, PRs and releases
//	go run ./scripts/upstream show 7ad03526 '#2841'    message and diff, no tests and docs
//	go run ./scripts/upstream decide skip '#2841' why  hide an item from the list
//
// It reads GitHub with gh, and fetches the upstream remote. It does not
// change a branch.
package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	repo          = "AlexxIT/go2rtc"
	remote        = "upstream"
	notesFile     = "UPSTREAM.md"
	decisionsFile = "scripts/upstream/decisions.tsv"
)

var verdicts = []string{"take", "have", "skip", "later"}

func main() {
	fork := flag.String("fork", "edge", "branch of the fork")
	since := flag.String("since", "", "oldest date to list, YYYY-MM-DD (default: the last review in "+notesFile+")")
	lines := flag.Int("lines", 400, "show: most diff lines of each item")
	noFetch := flag.Bool("no-fetch", false, "use the commits that are here already")
	flag.Parse()

	var err error
	switch args := flag.Args(); {
	case len(args) == 0 || args[0] == "list":
		err = list(*fork, *since, !*noFetch)
	case args[0] == "show" && len(args) > 1:
		err = show(args[1:], *lines)
	case args[0] == "decide" && len(args) > 3:
		err = decide(args[1], args[2], strings.Join(args[3:], " "))
	default:
		err = errors.New("usage: upstream [flags] [list | show ID... | decide VERDICT ID REASON]; VERDICT is " + strings.Join(verdicts, ", "))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "upstream:", err)
		os.Exit(1)
	}
}

// item is a commit or a PR of upstream that is not in the fork.
type item struct {
	id, head, base string // id is a short commit ID or #number
	branch         string // that a PR is for
	date, author   string
	title, where   string
	size, state    string
	areas          string
}

type pullRequest struct {
	Number      int
	Title       string
	UpdatedAt   time.Time
	Author      struct{ Login string }
	IsDraft     bool
	Additions   int
	Deletions   int
	HeadRefOid  string
	BaseRefName string
}

func list(fork, since string, fetch bool) error {
	if since == "" {
		notes, err := os.ReadFile(notesFile)
		if err != nil {
			return err
		}
		if since = lastReview(string(notes)); since == "" {
			return fmt.Errorf("no review date in %s, use -since", notesFile)
		}
	}
	if _, err := time.Parse(time.DateOnly, since); err != nil {
		return err
	}
	decided, err := readDecisions()
	if err != nil {
		return err
	}
	if fetch {
		if _, err := run("git", "fetch", "--quiet", "--prune", "--no-tags", remote); err != nil {
			return err
		}
	}
	ours, err := forkAreas(fork)
	if err != nil {
		return err
	}

	commits, err := missingCommits(fork, since, decided)
	if err != nil {
		return err
	}
	var prs []pullRequest
	out, err := run("gh", "pr", "list", "--repo", repo, "--state", "open", "--limit", "1000", "--json",
		"number,title,updatedAt,author,isDraft,additions,deletions,headRefOid,baseRefName")
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(out), &prs); err != nil {
		return err
	}
	pulls, older := openPulls(prs, since, decided)
	if len(pulls) > 0 && fetch {
		var heads []string
		for _, p := range pulls {
			heads = append(heads, p.head)
		}
		if err := fetchCommits(heads...); err != nil {
			return err
		}
	}
	releases, err := run("gh", "release", "list", "--repo", repo, "--limit", "10", "--json", "tagName,publishedAt",
		"--jq", `.[] | select(.publishedAt >= "`+since+`") | .tagName + " " + .publishedAt[0:10]`)
	if err != nil {
		return err
	}

	all := slices.Concat(commits, pulls)
	each(len(all), func(i int) { all[i].check(fork, ours) })
	fmt.Printf("since %s, %s %s, %s/master %s\n", since, fork, short(fork), remote, short(remote+"/master"))
	fmt.Println("state: clean or conflict when merged into the fork, same = the fork has it. An area with * is changed in the fork.")
	fmt.Printf("\nreleases: %s\n", cmp.Or(strings.Join(strings.Fields(releases), " "), "none"))
	fmt.Printf("decided take, not in the fork: %s\n", cmp.Or(strings.Join(withVerdict(decided, "take"), " "), "none"))
	fmt.Printf("\ncommits (%d)\n", len(commits))
	printItems(all[:len(commits)])
	fmt.Printf("\nopen PRs (%d, and %d not decided that are older)\n", len(pulls), older)
	printItems(all[len(commits):])
	return nil
}

var reviewLine = regexp.MustCompile(`(?m)^- Last review: (\d{4}-\d{2}-\d{2})\s*$`)

func lastReview(notes string) string {
	if m := reviewLine.FindStringSubmatch(notes); m != nil {
		return m[1]
	}
	return ""
}

// missingCommits lists the commits of each upstream branch whose patch is not
// in the fork: all of master, and the ones of the other branches from since. A
// commit is listed one time, for the first branch that has its patch.
func missingCommits(fork, since string, decided map[string]decision) ([]item, error) {
	out, err := run("git", "for-each-ref", "--sort=-committerdate", "--format=%(symref)%09%(refname:lstrip=3)", "refs/remotes/"+remote)
	if err != nil {
		return nil, err
	}
	branches := []string{"master"}
	for line := range strings.Lines(out) {
		if sym, name, _ := strings.Cut(strings.TrimRight(line, "\n"), "\t"); sym == "" && name != "master" {
			branches = append(branches, name)
		}
	}
	found := make([][]item, len(branches))
	errs := make([]error, len(branches))
	each(len(branches), func(i int) {
		args := []string{"log", "--cherry-pick", "--right-only", "--no-merges", "--format=%H%x09%cs%x09%an%x09%s"}
		if branches[i] != "master" {
			args = append(args, "--since="+since+"T00:00:00")
		}
		var out string
		out, errs[i] = run("git", append(args, fork+"..."+remote+"/"+branches[i])...)
		for line := range strings.Lines(out) {
			if f := strings.SplitN(strings.TrimRight(line, "\n"), "\t", 4); len(f) == 4 {
				found[i] = append(found[i], item{id: f[0][:8], head: f[0], base: f[0] + "^", date: f[1], author: f[2], title: f[3], where: branches[i]})
			}
		}
	})
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	var items []item
	seen := map[string]bool{}
	for _, it := range slices.Concat(found...) {
		key := it.author + "\t" + it.title
		if _, ok := decided[it.id]; ok || seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, it)
	}
	return items, nil
}

// openPulls selects the PRs that changed from since and have no decision, or
// have a new commit after it. older counts the others with no decision.
func openPulls(prs []pullRequest, since string, decided map[string]decision) (items []item, older int) {
	for _, p := range prs {
		id := fmt.Sprintf("#%d", p.Number)
		d, ok := decided[id]
		changed := ok && d.head != "" && !strings.HasPrefix(p.HeadRefOid, d.head)
		if ok && !changed {
			continue
		}
		date := p.UpdatedAt.Format(time.DateOnly)
		if !ok && date < since {
			older++
			continue
		}
		it := item{id: id, head: p.HeadRefOid, branch: p.BaseRefName, date: date, author: p.Author.Login, title: p.Title,
			where: p.BaseRefName, size: fmt.Sprintf("+%d-%d", p.Additions, p.Deletions)}
		if p.IsDraft {
			it.where += ",draft"
		}
		if changed {
			it.where += ",was " + d.verdict
		}
		items = append(items, it)
	}
	return items, older
}

// check finds the files of it, and tries the merge without a work tree.
func (it *item) check(fork string, ours map[string]bool) {
	if it.base == "" {
		if it.base = pullBase(it.branch, it.head); it.base == "" {
			it.state = "unknown"
			return
		}
	}
	out, err := run("git", "diff", "--numstat", "--no-renames", it.base, it.head)
	if err != nil {
		it.state = "unknown"
		return
	}
	files, added, deleted := numstat(out)
	it.areas = areas(files, ours)
	if it.size == "" {
		it.size = fmt.Sprintf("+%d-%d", added, deleted)
	}
	tree, err := run("git", "merge-tree", "--write-tree", "--name-only", "--no-messages", "--merge-base="+it.base, fork, it.head)
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		it.state = "conflict"
	case err != nil:
		it.state = "unknown"
	case strings.TrimSpace(tree) == revision(fork+"^{tree}"):
		it.state = "same"
	default:
		it.state = "clean"
	}
}

// pullBase is the commit that a PR for branch starts from.
func pullBase(branch, head string) string {
	out, err := run("git", "merge-base", remote+"/"+branch, head)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// fetchCommits gets the commits that are not here. They have no ref, so git
// removes them later.
func fetchCommits(ids ...string) error {
	ids = slices.DeleteFunc(ids, func(id string) bool { return revision(id+"^{commit}") != "" })
	if len(ids) == 0 {
		return nil
	}
	_, err := run("git", append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", remote}, ids...)...)
	return err
}

func numstat(out string) (files []string, added, deleted int) {
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimRight(line, "\n"), "\t", 3)
		if len(f) != 3 {
			continue
		}
		var a, d int // "-" for a binary file
		_, _ = fmt.Sscan(f[0], &a)
		_, _ = fmt.Sscan(f[1], &d)
		files, added, deleted = append(files, f[2]), added+a, deleted+d
	}
	return files, added, deleted
}

// area is the package of a file, or its top directory.
func area(file string) string {
	parts := strings.Split(file, "/")
	switch {
	case len(parts) == 1:
		if path.Ext(file) == ".md" {
			return "docs"
		}
		return file
	case len(parts) > 2 && (parts[0] == "internal" || parts[0] == "pkg"):
		return parts[0] + "/" + parts[1]
	}
	return parts[0]
}

func areas(files []string, ours map[string]bool) string {
	var names []string
	for _, f := range files {
		a := area(f)
		if ours[a] {
			a += "*"
		}
		if !slices.Contains(names, a) {
			names = append(names, a)
		}
	}
	slices.Sort(names)
	if len(names) > 6 {
		names = append(names[:6], fmt.Sprintf("%d more", len(names)-6))
	}
	return strings.Join(names, " ")
}

// forkAreas are the areas that the fork changed.
func forkAreas(fork string) (map[string]bool, error) {
	out, err := run("git", "diff", "--name-only", remote+"/master..."+fork)
	if err != nil {
		return nil, err
	}
	ours := map[string]bool{}
	for line := range strings.Lines(out) {
		ours[area(strings.TrimSpace(line))] = true
	}
	return ours, nil
}

func printItems(items []item) {
	for _, it := range items {
		fmt.Println(strings.Join([]string{it.id, it.date, it.state, it.size, it.where, clean(it.author), it.areas, clean(it.title)}, " | "))
	}
}

// clean removes the control characters from the text of other people.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 110 {
		s = string(r[:110]) + "..."
	}
	return s
}

// show prints the message and the diff of each item without the files that do
// not help a decision.
func show(ids []string, limit int) error {
	for _, id := range ids {
		head, base := id, id+"^"
		if n, ok := strings.CutPrefix(id, "#"); ok {
			out, err := run("gh", "pr", "view", n, "--repo", repo, "--json", "headRefOid,baseRefName,body,state,reviewDecision", "--jq",
				`.headRefOid, .baseRefName, "state " + .state + " " + .reviewDecision + "\n" + .body`)
			if err != nil {
				return err
			}
			var branch, body string
			head, body, _ = strings.Cut(out, "\n")
			branch, body, _ = strings.Cut(body, "\n")
			if err := fetchCommits(head); err != nil {
				return err
			}
			if base = pullBase(branch, head); base == "" {
				return fmt.Errorf("%s has no common commit with %s", id, branch)
			}
			fmt.Printf("### %s %s\n%s\n", id, head[:8], cut(body, 30))
		} else {
			out, err := run("git", "log", "-1", "--format=### %h %cs %an%n%B", id)
			if err != nil {
				return err
			}
			fmt.Print(out)
		}
		out, err := run("git", "diff", "--stat=100", base, head)
		if err != nil {
			return err
		}
		fmt.Print(out)
		if out, err = run("git", "diff", base, head, "--", ".", ":!*_test.go", ":!*.md", ":!go.sum", ":!website", ":!package-lock.json"); err != nil {
			return err
		}
		fmt.Println(cut(out, limit))
	}
	return nil
}

func cut(s string, limit int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) <= limit {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:limit], "\n") + fmt.Sprintf("\n[%d more lines]", len(lines)-limit)
}

// decision is a line of decisionsFile: ID, verdict, date, head, reason.
type decision struct{ verdict, head string }

// withVerdict lists the IDs that have verdict.
func withVerdict(decided map[string]decision, verdict string) (ids []string) {
	for id, d := range decided {
		if d.verdict == verdict {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func readDecisions() (map[string]decision, error) {
	b, err := os.ReadFile(decisionsFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseDecisions(string(b))
}

// parseDecisions refuses a second line for an ID.
func parseDecisions(text string) (map[string]decision, error) {
	decided := map[string]decision{}
	n := 0
	for line := range strings.Lines(text) {
		n++
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "ID\t") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 5 || !slices.Contains(verdicts, f[1]) {
			return nil, fmt.Errorf("%s:%d: want ID, verdict, date, head and reason", decisionsFile, n)
		}
		if _, ok := decided[f[0]]; ok {
			return nil, fmt.Errorf("%s:%d: second line for %s", decisionsFile, n, f[0])
		}
		decided[f[0]] = decision{verdict: f[1], head: f[3]}
	}
	return decided, nil
}

func decide(verdict, id, reason string) error {
	if !slices.Contains(verdicts, verdict) {
		return fmt.Errorf("verdict %q is not one of %s", verdict, strings.Join(verdicts, ", "))
	}
	head := ""
	if n, ok := strings.CutPrefix(id, "#"); ok {
		out, err := run("gh", "pr", "view", n, "--repo", repo, "--json", "headRefOid", "--jq", ".headRefOid[0:8]")
		if err != nil {
			return err
		}
		head = strings.TrimSpace(out)
	} else {
		full := revision(id + "^{commit}")
		if full == "" {
			return fmt.Errorf("no commit %q", id)
		}
		id = full[:8]
	}
	text, err := os.ReadFile(decisionsFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	line := strings.Join([]string{id, verdict, time.Now().Format(time.DateOnly), head, clean(reason)}, "\t")
	return os.WriteFile(decisionsFile, []byte(record(string(text), id, line)), 0o644)
}

// record puts line in the place of the line of id, or at the end.
func record(text, id, line string) string {
	if text == "" {
		text = "ID\tVerdict\tDate\tHead\tReason\n"
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	same := func(l string) bool { return strings.HasPrefix(l, id+"\t") }
	if i := slices.IndexFunc(lines, same); i >= 0 {
		lines[i] = line
	} else {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

func short(rev string) string {
	if full := revision(rev); full != "" {
		return full[:8]
	}
	return "unknown"
}

func revision(rev string) string {
	out, err := run("git", "rev-parse", "--verify", "--quiet", rev)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// each calls f for 0 to n-1, some at a time.
func each(n int, f func(i int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i := range n {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}

func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%s %s: %w: %s", name, args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
