package docbrowser

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/truss/hosts/go"
	"github.com/DocumentDrivenDX/truss/hosts/go/local"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

//go:embed graphstore/truss.catalog
var scaleTrussCatalog []byte

const (
	scaleMaxPeakPSSBytes = 1_200_000_000 // 1,200 MB decimal
	scaleScopes          = 4
	scaleLinkEvery       = 10
	scaleWarmEditCount   = 300 // > singleBatchMaxOps (256) to force multi-batch slot swap
)

type scaleSample struct {
	at        time.Time
	totalPSS  int64
	goPSS     int64
	pgPSS     int64
	totalRSS  int64
	procCount int
}

// TestTrussScaleFirstStart measures cold first-start time and simultaneous
// process-tree PSS (ddx Go process + private PostgreSQL subprocesses) at
// 25,000 and 100,000 invented documents across 4 scopes (~90-byte invented
// titles, ~1,700-byte mostly incompressible invented markdown bodies, and
// sparse alternating intra-/cross-scope links on every 10th document).
//
// Opt-in via DDX_TRUSS_SCALE=1 because it generates >225 MB of invented files
// and runs full cold PostgreSQL loads. Uses DDX_SCALE_BINARY if set, else
// builds cli/build/ddx into the temp directory. Always deletes temp stores.
func TestTrussScaleFirstStart(t *testing.T) {
	if os.Getenv("DDX_TRUSS_SCALE") != "1" {
		t.Skip("set DDX_TRUSS_SCALE=1 to run the 25,000 / 100,000 document measurement")
	}
	skipUnlessTrussHost(t)

	tempParent := "/var/tmp"
	if info, err := os.Stat(tempParent); err != nil || !info.IsDir() {
		tempParent = ""
	}
	base, err := os.MkdirTemp(tempParent, "ddx-truss-scale-*")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, os.RemoveAll(base))
	}()

	binary := os.Getenv("DDX_SCALE_BINARY")
	if binary == "" {
		built := filepath.Join(base, "ddx")
		cmd := exec.Command("go", "build", "-o", built, ".")
		cmd.Dir = filepath.Join("..", "..")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		binary = built
	}

	sizes := []int{25_000, 100_000}
	if only := os.Getenv("DDX_TRUSS_SCALE_ONLY"); only != "" {
		n, err := strconv.Atoi(only)
		require.NoError(t, err)
		sizes = []int{n}
	}

	for _, docCount := range sizes {
		t.Run(fmt.Sprintf("%d_docs", docCount), func(t *testing.T) {
			runScaleCase(t, binary, base, docCount)
		})
	}
}

func runScaleCase(t *testing.T, binary, base string, docCount int) {
	t.Helper()
	caseDir := filepath.Join(base, fmt.Sprintf("n%d", docCount))
	corpusDir := filepath.Join(caseDir, "corpus")
	stateDir := filepath.Join(caseDir, "state")
	cacheDir := filepath.Join(caseDir, "cache")
	for _, d := range []string{corpusDir, stateDir, cacheDir} {
		require.NoError(t, os.MkdirAll(d, 0o700))
	}
	defer func() { _ = os.RemoveAll(caseDir) }()

	genStart := time.Now()
	configs, corpusBytes := generateScaleCorpus(t, corpusDir, docCount)
	genElapsed := time.Since(genStart)

	sock, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := sock.Addr().(*net.TCPAddr).Port
	require.NoError(t, sock.Close())

	workspace := fmt.Sprintf("scale-%d", docCount)
	args := []string{"doc", "browse", "--workspace", workspace, "--port", strconv.Itoa(port)}
	for _, cfg := range configs {
		args = append(args, "--project", cfg.Name+"="+cfg.Path)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 85*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = append(os.Environ(),
		"XDG_STATE_HOME="+stateDir,
		"XDG_CACHE_HOME="+cacheDir,
		"DDX_DISABLE_UPDATE_CHECK=1",
	)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)

	startTime := time.Now()
	require.NoError(t, cmd.Start())

	startSampler := func() (stop func() (scaleSample, int64, int64, int)) {
		stopCh := make(chan struct{})
		var wg sync.WaitGroup
		var peak scaleSample
		var peakGo, peakPG int64
		var samples int
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			var lastProcScan time.Time
			var pgRoots []int
			for {
				scanProc := len(pgRoots) == 0 || time.Since(lastProcScan) >= time.Second
				if scanProc {
					lastProcScan = time.Now()
				}
				s, foundPGs := sampleTreePSS(cmd.Process.Pid, pgRoots, stateDir, scanProc)
				pgRoots = foundPGs
				if s.totalPSS > peak.totalPSS {
					peak = s
				}
				if s.goPSS > peakGo {
					peakGo = s.goPSS
				}
				if s.pgPSS > peakPG {
					peakPG = s.pgPSS
				}
				if s.procCount > 0 {
					samples++
				}
				select {
				case <-stopCh:
					return
				case <-ticker.C:
				}
			}
		}()
		return func() (scaleSample, int64, int64, int) {
			close(stopCh)
			wg.Wait()
			return peak, peakGo, peakPG, samples
		}
	}

	stopCold := startSampler()

	reader := bufio.NewReader(stdout)
	launchCh := make(chan struct {
		line string
		err  error
	}, 1)
	go func() {
		line, err := reader.ReadString('\n')
		launchCh <- struct {
			line string
			err  error
		}{line, err}
	}()

	var launchLine string
	select {
	case res := <-launchCh:
		require.NoError(t, res.err, "ddx stderr: %s", stderr.String())
		launchLine = strings.TrimSpace(res.line)
	case <-ctx.Done():
		stopCold()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("timed out waiting for launch URL; stderr: %s", stderr.String())
	}
	firstStartElapsed := time.Since(startTime)
	coldPeak, coldPeakGo, coldPeakPG, coldSamples := stopCold()
	require.Contains(t, launchLine, "http://127.0.0.1:")

	// Extract launch URL, exchange for a session token, and grab the current
	// cursor position before editing docs for the warm multi-batch HTTP refresh.
	launchURL, err := url.Parse(launchLine)
	require.NoError(t, err)
	origin := launchURL.Scheme + "://" + launchURL.Host
	launchToken, ok := strings.CutPrefix(launchURL.Fragment, "t=")
	require.True(t, ok && launchToken != "", "unexpected launch URL %q", launchLine)

	httpClient := &http.Client{Timeout: 0}
	postJSON := func(path string, body []byte, bearer string) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Origin", origin)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		return resp.StatusCode, data, err
	}

	status, body, err := postJSON("/session", nil, launchToken)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, string(body))
	var sess struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(body, &sess))
	require.NotEmpty(t, sess.Token)

	// Edit >256 invented docs so the warm HTTP refresh forces a multi-batch swap to slot-b.
	updateScaleDocs(t, configs, scaleWarmEditCount)

	stopWarm := startSampler()
	warmStart := time.Now()
	refreshDone := make(chan struct {
		status int
		body   []byte
		err    error
	}, 1)
	go func() {
		st, b, e := postJSON("/api/refresh", nil, sess.Token)
		refreshDone <- struct {
			status int
			body   []byte
			err    error
		}{st, b, e}
	}()

	// Probe the HTTP server while the warm multi-batch refresh is in flight;
	// a concurrent refresh must return 409 busy promptly without blocking.
	time.Sleep(2 * time.Second)
	busyProbeStart := time.Now()
	busyStatus, busyBody, busyErr := postJSON("/api/refresh", nil, sess.Token)
	busyProbeElapsed := time.Since(busyProbeStart)

	warmRes := <-refreshDone
	warmElapsed := time.Since(warmStart)
	warmPeak, warmPeakGo, warmPeakPG, warmSamples := stopWarm()
	require.NoError(t, warmRes.err)
	require.Equal(t, http.StatusNoContent, warmRes.status, string(warmRes.body))
	require.NoError(t, busyErr)
	require.Equal(t, http.StatusConflict, busyStatus, string(busyBody))
	require.Contains(t, string(busyBody), `"busy"`)

	// Stop cleanly so PostgreSQL flushes and exits before we verify stored records.
	_ = stdin.Close()
	require.NoError(t, cmd.Process.Signal(os.Interrupt))
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	select {
	case err := <-waitDone:
		if err != nil {
			t.Logf("ddx exit after interrupt: %v (stderr: %s)", err, stderr.String())
		}
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		<-waitDone
		t.Fatalf("ddx did not exit within 60s after interrupt; stderr: %s", stderr.String())
	}
	_, _ = io.Copy(io.Discard, reader)

	storeDir := filepath.Join(stateDir, "ddx", "doc-browser", workspace, "truss")
	diskBytes := dirSizeBytes(t, storeDir)

	activeBytes, err := os.ReadFile(filepath.Join(storeDir, "active"))
	require.NoError(t, err)
	activeSlot := strings.TrimSpace(string(activeBytes))
	require.Equal(t, "slot-b", activeSlot)
	require.NoDirExists(t, filepath.Join(storeDir, "slot-a"))

	// Reopen the active slot with real Truss 0.2.0 and stream Graph.Changes
	// to verify all nodes and links committed intact.
	verifyStart := time.Now()
	catalog, err := truss.OpenCatalog(scaleTrussCatalog, truss.CatalogOptions{})
	require.NoError(t, err)
	localCache := filepath.Join(cacheDir, "truss")
	db, err := local.Open(ctx, local.Options{Dir: filepath.Join(storeDir, activeSlot), Cache: localCache, Catalog: catalog})
	require.NoError(t, err)
	reopenElapsed := time.Since(verifyStart)

	streamStart := time.Now()
	var gotNodes, gotLinks int
	var payloadBytes, wireBytes int64
	var sampleOK bool
	err = db.Read(ctx, func(tx pgx.Tx) error {
		_, err := db.Graph().Changes(ctx, tx, "", func(ch truss.Change) error {
			if raw, err := json.Marshal(ch); err == nil {
				wireBytes += int64(len(raw))
			}
			switch {
			case ch.Node != nil:
				gotNodes++
				if !sampleOK && len(ch.Node.Key) == 2 && ch.Node.Key[0].Text() == "scope-0" && ch.Node.Key[1].Text() == "DOC-000000" {
					for _, f := range ch.Node.Fields {
						if f.Name == "payload" && strings.Contains(f.Value.Text(), "Updated Revision") {
							sampleOK = true
						}
					}
				}
				for _, f := range ch.Node.Fields {
					payloadBytes += int64(len(f.Value.Text()))
				}
			case ch.Link != nil:
				gotLinks++
				for _, f := range ch.Link.Fields {
					payloadBytes += int64(len(f.Value.Text()))
				}
			}
			return nil
		})
		return err
	})
	streamElapsed := time.Since(streamStart)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	wantLinks := (docCount + scaleLinkEvery - 1) / scaleLinkEvery
	require.Equal(t, docCount, gotNodes, "node count mismatch")
	require.Equal(t, wantLinks, gotLinks, "link count mismatch")
	require.True(t, sampleOK, "expected updated sample document payload to round-trip intact")

	loadAvg := "unknown"
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 3 {
			loadAvg = strings.Join(fields[:3], ",")
		}
	}

	t.Logf("docs=%d links=%d corpus=%.1fMB payload_bytes=%.1fMB wire_bytes=%.1fMB store_disk=%.1fMB gen=%v first_start=%v warm_multibatch_refresh=%v warm_busy_probe=%v reopen=%v changes_stream=%v loadavg=%s",
		docCount, wantLinks,
		float64(corpusBytes)/1e6,
		float64(payloadBytes)/1e6,
		float64(wireBytes)/1e6,
		float64(diskBytes)/1e6,
		genElapsed.Round(time.Millisecond),
		firstStartElapsed.Round(time.Millisecond),
		warmElapsed.Round(time.Millisecond),
		busyProbeElapsed.Round(time.Millisecond),
		reopenElapsed.Round(time.Millisecond),
		streamElapsed.Round(time.Millisecond),
		loadAvg,
	)
	t.Logf("cold_peak_simultaneous_pss=%.1fMB (go=%.1fMB pg=%.1fMB procs=%d) cold_peak_individual_go=%.1fMB cold_peak_individual_pg=%.1fMB cold_peak_rss=%.1fMB cold_samples=%d cap=1200.0MB",
		float64(coldPeak.totalPSS)/1e6,
		float64(coldPeak.goPSS)/1e6,
		float64(coldPeak.pgPSS)/1e6,
		coldPeak.procCount,
		float64(coldPeakGo)/1e6,
		float64(coldPeakPG)/1e6,
		float64(coldPeak.totalRSS)/1e6,
		coldSamples,
	)
	t.Logf("warm_peak_simultaneous_pss=%.1fMB (go=%.1fMB pg=%.1fMB procs=%d) warm_peak_individual_go=%.1fMB warm_peak_individual_pg=%.1fMB warm_peak_rss=%.1fMB warm_samples=%d cap=1200.0MB",
		float64(warmPeak.totalPSS)/1e6,
		float64(warmPeak.goPSS)/1e6,
		float64(warmPeak.pgPSS)/1e6,
		warmPeak.procCount,
		float64(warmPeakGo)/1e6,
		float64(warmPeakPG)/1e6,
		float64(warmPeak.totalRSS)/1e6,
		warmSamples,
	)
	require.LessOrEqualf(t, coldPeak.totalPSS, int64(scaleMaxPeakPSSBytes),
		"cold peak simultaneous PSS %.1f MB exceeded 1,200 MB cap", float64(coldPeak.totalPSS)/1e6)
	require.LessOrEqualf(t, warmPeak.totalPSS, int64(scaleMaxPeakPSSBytes),
		"warm peak simultaneous PSS %.1f MB exceeded 1,200 MB cap", float64(warmPeak.totalPSS)/1e6)
}

func updateScaleDocs(t *testing.T, configs []struct{ Name, Path string }, count int) {
	t.Helper()
	for i := range count {
		s := i % scaleScopes
		id := fmt.Sprintf("DOC-%06d", i)
		shard := fmt.Sprintf("%02d", (i/scaleScopes)%100)
		path := filepath.Join(configs[s].Path, "docs", shard, id+".md")
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		oldHdr := fmt.Sprintf("# Invented Spec %06d — Module Architecture and Verification Notes", i)
		newHdr := fmt.Sprintf("# Invented Spec %06d — Updated Revision", i)
		updated := strings.Replace(string(data), oldHdr, newHdr, 1)
		require.NotEqual(t, string(data), updated, "failed to update %s", path)
		require.NoError(t, os.WriteFile(path, []byte(updated), 0o644))
	}
}

func generateScaleCorpus(t *testing.T, root string, docCount int) ([]struct{ Name, Path string }, int64) {
	t.Helper()
	configs := make([]struct{ Name, Path string }, scaleScopes)
	for s := range scaleScopes {
		name := fmt.Sprintf("scope-%d", s)
		proj := filepath.Join(root, name)
		docs := filepath.Join(proj, "docs")
		require.NoError(t, os.MkdirAll(docs, 0o755))
		// Declare roots explicitly via .ddx/graphs/docs.yml.
		graphs := filepath.Join(proj, ".ddx", "graphs")
		require.NoError(t, os.MkdirAll(graphs, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(graphs, "docs.yml"), []byte("roots:\n  - docs\n"), 0o644))
		configs[s] = struct{ Name, Path string }{Name: name, Path: proj}
	}

	// Deterministic pseudo-random printable word stream for ~1,800-byte mostly
	// incompressible invented markdown bodies.
	vocab := []string{
		"alder", "basin", "cedar", "delta", "ember", "fjord", "grove", "haven",
		"inlet", "juniper", "kelp", "larch", "marsh", "north", "osier", "pine",
		"quartz", "ridge", "sedge", "tarn", "umber", "vale", "willow", "yarrow",
		"amber", "birch", "cairn", "dune", "estuary", "fern", "granite", "heather",
	}

	var totalBytes int64
	var b strings.Builder
	b.Grow(2400)
	for i := range docCount {
		s := i % scaleScopes
		id := fmt.Sprintf("DOC-%06d", i)
		shard := fmt.Sprintf("%02d", (i/scaleScopes)%100)
		dir := filepath.Join(configs[s].Path, "docs", shard)
		if i < scaleScopes*100 {
			require.NoError(t, os.MkdirAll(dir, 0o755))
		}
		b.Reset()
		fmt.Fprintf(&b, "---\nddx:\n  id: %s\n", id)
		if i%scaleLinkEvery == 0 {
			step := 17
			if (i/scaleLinkEvery)%2 == 0 {
				step = 20 // Same scope (divisible by scaleScopes=4).
			}
			targetIdx := (i + step) % docCount
			if targetIdx == i {
				targetIdx = (i + 1) % docCount
			}
			ts := targetIdx % scaleScopes
			tid := fmt.Sprintf("DOC-%06d", targetIdx)
			b.WriteString("  depends_on:\n")
			if ts == s {
				fmt.Fprintf(&b, "    - %s\n", tid)
			} else {
				fmt.Fprintf(&b, "    - scope-%d:%s\n", ts, tid)
			}
		}
		x := uint64(i)*6364136223846793005 + 1442695040888963407
		fmt.Fprintf(&b, "---\n# Invented Spec %06d — Module Architecture and Verification Notes\n\n", i)
		for b.Len() < 1850 {
			x = x*6364136223846793005 + 1442695040888963407
			w := vocab[(x>>59)&31]
			b.WriteString(w)
			if (x>>55)&7 == 0 {
				fmt.Fprintf(&b, "-%x. ", (x>>32)&0xffff)
			} else {
				b.WriteByte(' ')
			}
		}
		b.WriteByte('\n')
		path := filepath.Join(dir, id+".md")
		data := []byte(b.String())
		require.NoError(t, os.WriteFile(path, data, 0o644))
		totalBytes += int64(len(data))
	}
	return configs, totalBytes
}

func sampleTreePSS(rootPID int, knownPGs []int, stateDir string, scanProc bool) (scaleSample, []int) {
	seen := map[int]bool{}
	var queue []int
	add := func(pid int) {
		if pid > 0 && !seen[pid] {
			seen[pid] = true
			queue = append(queue, pid)
		}
	}
	add(rootPID)
	pgSet := map[int]bool{}
	for _, pid := range knownPGs {
		if pid > 0 && pid != rootPID {
			pgSet[pid] = true
			add(pid)
		}
	}

	// Scan /proc/*/cmdline periodically so dual-slot warm refreshes sum all
	// active PostgreSQL processes matching stateDir simultaneously.
	if scanProc {
		pgSet = map[int]bool{}
		if procs, err := os.ReadDir("/proc"); err == nil {
			marker := []byte(stateDir)
			for _, entry := range procs {
				if !entry.IsDir() {
					continue
				}
				pid, err := strconv.Atoi(entry.Name())
				if err != nil || pid == rootPID {
					continue
				}
				raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
				if err == nil && bytes.Contains(raw, marker) {
					pgSet[pid] = true
					add(pid)
				}
			}
		}
	}

	// Walk /proc/<pid>/task/*/children from rootPID and every discovered PG process.
	for i := 0; i < len(queue); i++ {
		pid := queue[i]
		tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
		if err != nil {
			continue
		}
		for _, task := range tasks {
			raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%s/children", pid, task.Name()))
			if err != nil {
				continue
			}
			for _, field := range strings.Fields(string(raw)) {
				if child, err := strconv.Atoi(field); err == nil {
					add(child)
				}
			}
		}
	}

	var out scaleSample
	out.at = time.Now()
	for pid := range seen {
		pss, rss, ok := readProcPSS(pid)
		if !ok {
			continue
		}
		out.totalPSS += pss
		out.totalRSS += rss
		out.procCount++
		if pid == rootPID {
			out.goPSS += pss
		} else {
			out.pgPSS += pss
		}
	}
	foundPGs := make([]int, 0, len(pgSet))
	for pid := range pgSet {
		foundPGs = append(foundPGs, pid)
	}
	return out, foundPGs
}

func readProcPSS(pid int) (pssBytes, rssBytes int64, ok bool) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if after, found := strings.CutPrefix(line, "Pss:"); found {
			fields := strings.Fields(after)
			if len(fields) >= 1 {
				if kb, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
					pssBytes = kb * 1024
				}
			}
		} else if after, found := strings.CutPrefix(line, "Rss:"); found {
			fields := strings.Fields(after)
			if len(fields) >= 1 {
				if kb, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
					rssBytes = kb * 1024
				}
			}
		}
	}
	return pssBytes, rssBytes, pssBytes > 0 || rssBytes > 0
}

func dirSizeBytes(t *testing.T, dir string) int64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err == nil {
			total += info.Size()
		}
		return nil
	})
	require.NoError(t, err)
	return total
}
