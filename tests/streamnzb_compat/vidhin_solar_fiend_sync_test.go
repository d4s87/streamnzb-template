package streamnzb_compat

// Permanent regression for the 2026-12-05 Vidhin sync (PR #107): upstream
// added SoLaR to Radarr HD BluRay T2 and UHD BluRay T2, and FIEND to Radarr
// Web T3, so they now map into DraCuLa's "Movies HD BluRay T2 Groups",
// "Movies UHD BluRay T2 Groups" and "Movies WEB T3 Groups" (Movie kind only).
//
// Two kinds of guarantee live here, deliberately separated:
//   - Policy guarantees (the +300/+100 tier payouts, tier-family and
//     content-kind scoping, near-miss rejection, and what trusted/tier
//     membership exempts from "Reject bad 4K BluRay", "Unknown resolution",
//     "Reject suspicious 4K upscale" and "Adaptive HD x265") hold for any
//     group that is a member.
//   - Membership of SoLaR and FIEND themselves is vendored upstream data. If a
//     future reviewed Vidhin sync legitimately removes or moves either group,
//     update the group constants below deliberately rather than weakening the
//     policy assertions.
//
// Runs against both exact published profiles and the real synced Define
// library; against the pre-#107 library every positive case fails.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	jhin "github.com/dreulavelle/jhin/parser"

	"streamnzb/pkg/core/config"
	"streamnzb/pkg/release"
	"streamnzb/pkg/search/diag"
	"streamnzb/pkg/search/ranking"
	"streamnzb/pkg/search/rules"
	"streamnzb/pkg/search/triage"
)

// Vendored memberships, one constant per Define so a sync that moves a group
// in one list changes exactly one constant (TestVidhinSolarFiendDefineMembership
// names which); every fixture uses the constant of the list it exercises, so
// none can keep a former member. qoqHDOnlyGroup is a trusted Movie
// group in HD BluRay T2 only (no UHD BluRay or WEB tier): the negative control
// proving the 4K guards exempt their tier lists, not every trusted group.
const (
	solarHDT2Group  = "SoLaR" // Movies HD BluRay T2 Groups
	solarUHDT2Group = "SoLaR" // Movies UHD BluRay T2 Groups
	fiendWebT3Group = "FIEND" // Movies WEB T3 Groups
	qoqHDOnlyGroup  = "QOQ"   // Movies HD BluRay T2 Groups only
)

var solarFiendTierName = regexp.MustCompile(`^(Movies|Shows|Anime).* T[0-9]+$`)

// solarFiendTierPayouts keeps only release-group tier rules ("<Kind> ... T<n>").
func solarFiendTierPayouts(r ranking.Result) map[string]int {
	out := map[string]int{}
	for name, score := range webT2Payouts(r) {
		if solarFiendTierName.MatchString(name) {
			out[name] = score
		}
	}
	return out
}

// solarFiendProfiles compiles each exact published payload with its own preset,
// scoring map and rules (webT2Profiles hardcodes the preset and drops scoring)
// against the real Define Library.
func solarFiendProfiles(t *testing.T) map[string]*ranking.Profile {
	t.Helper()
	defines := loadDefineLibrary(t)
	out := map[string]*ranking.Profile{}
	for name, path := range map[string]string{"samsung": "../../profile.txt", "neutral": "../../profile-neutral.txt"} {
		payload := loadProfilePayload(t, path, name)
		if payload.Preset == "" || len(payload.Scoring) == 0 {
			t.Fatalf("%s published profile has no preset/scoring map; fixtures would not match production", name)
		}
		profile, err := ranking.Compile(
			config.FilterProfileConfig{Name: "vidhin-solar-fiend-sync-" + name, Preset: payload.Preset, Scoring: payload.Scoring, Rules: payload.Rules},
			defines...,
		)
		if err != nil {
			t.Fatalf("compile %s published profile: %v", name, err)
		}
		out[name] = profile
	}
	return out
}

// solarFiendKept applies the pool and requires title to be kept.
func solarFiendKept(t *testing.T, variant string, profile *ranking.Profile, req ranking.Request, pool []hhwebCand, title string) ranking.Result {
	t.Helper()
	r, ok := webT2Apply(profile, req, pool, title)
	if !ok || !r.Torrent.Fetch {
		t.Fatalf("%s: %q not kept (found=%v rejections=%v)", variant, title, ok, r.Torrent.Rejections)
	}
	return r
}

// solarFiendRejectedBy reports a rejection by exactly the named rule. The engine
// writes a reject-action rule as diag.RuleRejectionPrefix + Name and nothing else
// (limits append a "(over the limit ...)" suffix), so a similarly named rule such
// as "<Name> (legacy)" never matches. See TestVidhinSolarFiendRejectionMatcher.
func solarFiendRejectedBy(r ranking.Result, rule string) bool {
	return !r.Torrent.Fetch && slices.Contains(r.Torrent.Rejections, diag.RuleRejectionPrefix+rule)
}

// TestVidhinSolarFiendDefineMembership pins the vendored memberships one
// Define at a time. A failure here (after a reviewed sync moves a group) names
// the exact list; update that constant and re-read the policy tests it feeds.
func TestVidhinSolarFiendDefineMembership(t *testing.T) {
	defines := loadDefineLibrary(t)
	member := func(t *testing.T, define, title string) bool {
		t.Helper()
		probe := "probe: " + define
		set, err := rules.Compile([]config.RuleConfig{{Name: probe, When: fmt.Sprintf("matched(%q)", define), Points: 1}}, defines...)
		if err != nil {
			t.Fatalf("compile %s probe: %v", define, err)
		}
		cand := triage.Candidate{Release: &release.Release{Title: title}}
		env := rules.BuildEnv(cand, jhin.Parse(title), rules.Context{Kind: ranking.KindMovie})
		return ruleMatched(set.Evaluate(env, ranking.KindMovie), probe)
	}
	cases := []struct {
		define, group, res, source string
		want                       bool
	}{
		{"Movies HD BluRay T2 Groups", solarHDT2Group, "1080p", "BluRay", true},
		{"Movies UHD BluRay T2 Groups", solarUHDT2Group, "2160p", "BluRay", true},
		{"Movies WEB T3 Groups", fiendWebT3Group, "2160p", "WEB-DL", true},
		// qoqHDOnlyGroup must stay HD-only for the 4K-guard negative controls.
		{"Movies HD BluRay T2 Groups", qoqHDOnlyGroup, "1080p", "BluRay", true},
		{"Movies UHD BluRay T1 Groups", qoqHDOnlyGroup, "2160p", "BluRay", false},
		{"Movies UHD BluRay T2 Groups", qoqHDOnlyGroup, "2160p", "BluRay", false},
		{"Movies UHD BluRay T3 Groups", qoqHDOnlyGroup, "2160p", "BluRay", false},
		{"Movies WEB T1 Groups", qoqHDOnlyGroup, "2160p", "WEB-DL", false},
		{"Movies WEB T2 Groups", qoqHDOnlyGroup, "2160p", "WEB-DL", false},
		{"Movies WEB T3 Groups", qoqHDOnlyGroup, "2160p", "WEB-DL", false},
	}
	for _, c := range cases {
		t.Run(c.define+"/"+c.group, func(t *testing.T) {
			title := webT2Movie(c.res, c.source, "x265", c.group)
			if got := member(t, c.define, title); got != c.want {
				t.Errorf("%q in %s = %v, want %v", c.group, c.define, got, c.want)
			}
		})
	}
}

// TestVidhinSolarFiendTrustedDefine: SoLaR and FIEND are Trusted Release
// Groups for Movies only, by whole case-insensitive group name -- checked on
// the Define itself rather than inferred from a missing tier bonus.
func TestVidhinSolarFiendTrustedDefine(t *testing.T) {
	const probe = "probe: Trusted Release Groups"
	set, err := rules.Compile(
		[]config.RuleConfig{{Name: probe, When: `matched("Trusted Release Groups")`, Points: 1}},
		loadDefineLibrary(t)...,
	)
	if err != nil {
		t.Fatalf("compile trusted probe: %v", err)
	}
	trusted := func(kind, title string) bool {
		t.Helper()
		cand := triage.Candidate{Release: &release.Release{Title: title}}
		env := rules.BuildEnv(cand, jhin.Parse(title), rules.Context{Kind: kind})
		return ruleMatched(set.Evaluate(env, kind), probe)
	}

	type tc struct {
		name  string
		kind  string
		title string
		want  bool
	}
	var cases []tc
	for _, g := range []struct{ group, res, source string }{
		{solarHDT2Group, "1080p", "BluRay"},
		{solarUHDT2Group, "2160p", "BluRay"},
		{fiendWebT3Group, "2160p", "WEB-DL"},
	} {
		cases = append(cases,
			tc{"movie " + g.group + " " + g.res, ranking.KindMovie, webT2Movie(g.res, g.source, "x265", g.group), true},
			tc{"movie " + strings.ToUpper(g.group), ranking.KindMovie, webT2Movie(g.res, g.source, "x265", strings.ToUpper(g.group)), true},
			tc{"movie " + strings.ToLower(g.group), ranking.KindMovie, webT2Movie(g.res, g.source, "x265", strings.ToLower(g.group)), true},
			tc{"movie " + g.group + "X", ranking.KindMovie, webT2Movie(g.res, g.source, "x265", g.group+"X"), false},
			tc{"movie X" + g.group, ranking.KindMovie, webT2Movie(g.res, g.source, "x265", "X"+g.group), false},
			tc{"series " + g.group, ranking.KindSeries, webT2Series(g.res, g.source, "x265", g.group), false},
			tc{"anime movie " + g.group, ranking.KindAnimeMovie, webT2Movie(g.res, g.source, "x265", g.group), false},
			tc{"anime show " + g.group, ranking.KindAnimeShow, webT2Series(g.res, g.source, "x265", g.group), false},
		)
	}
	// The HD-only QOQ negative controls of the 4K guards are only meaningful if they are trusted,
	// in the exact title shapes those controls use (the per-Define test pins that QOQ is HD-only).
	for _, shape := range []struct{ res, source string }{{"2160p", "BluRay"}, {"2160p", "WEB-DL"}} {
		cases = append(cases, tc{"movie " + qoqHDOnlyGroup + " " + shape.res + " " + shape.source, ranking.KindMovie, webT2Movie(shape.res, shape.source, "H265", qoqHDOnlyGroup), true})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := trusted(c.kind, c.title); got != c.want {
				t.Errorf("%s %q trusted = %v, want %v", c.kind, c.title, got, c.want)
			}
		})
	}
}

// TestVidhinSolarFiendTierScore: exact tier name and payout, no wrong-family
// or simultaneous tier payout, parity with an existing member of the same
// tier, +delta over an unclassified control, case-insensitivity, near-misses
// and Solar-titled releases from other groups.
func TestVidhinSolarFiendTierScore(t *testing.T) {
	cases := []struct {
		name   string
		res    string
		source string
		group  string
		peer   string // existing member of the same tier
		tier   string
		points int
		pad    []hhwebCand // keeps the pool valid for 2160p BluRay (see UHD note)
	}{
		{"SoLaR HD BluRay T2", "1080p", "BluRay", solarHDT2Group, qoqHDOnlyGroup, "Movies HD BluRay T2", 300, nil},
		// "Reject bad 4K BluRay" is pool-wide: a 2160p remux keeps controls alive
		// so rank can be compared; the remux itself is never the subject.
		{"SoLaR UHD BluRay T2", "2160p", "BluRay", solarUHDT2Group, "HiDt", "Movies UHD BluRay T2", 300,
			[]hhwebCand{{title: "Example.Movie.2020.2160p.BluRay.REMUX-ANCHOR"}}},
		{"FIEND WEB T3", "1080p", "AMZN.WEB-DL", fiendWebT3Group, "BLOOM", "Movies WEB T3", 100, nil},
	}

	for variant, profile := range solarFiendProfiles(t) {
		for _, tc := range cases {
			t.Run(variant+"/"+tc.name, func(t *testing.T) {
				title := func(group string) string { return webT2Movie(tc.res, tc.source, "H264", group) }
				// Three candidates per resolution/source bucket stays inside "Best 3 per R/Q";
				// case variants and negatives get their own pool for the same reason.
				pool := append(append([]hhwebCand{}, tc.pad...),
					hhwebCand{title: title(tc.group)},
					hhwebCand{title: title(tc.peer)},
					hhwebCand{title: title("ZZZCONTROL")},
				)
				get := func(group string) ranking.Result {
					return solarFiendKept(t, variant, profile, webT2MovieReq, pool, title(group))
				}

				r := get(tc.group)
				if got := solarFiendTierPayouts(r); len(got) != 1 || got[tc.tier] != tc.points {
					t.Fatalf("tier payouts = %v, want exactly {%s: %d}", got, tc.tier, tc.points)
				}
				if peer := get(tc.peer); peer.Torrent.Rank != r.Torrent.Rank {
					t.Errorf("rank %d != existing tier member %s rank %d", r.Torrent.Rank, tc.peer, peer.Torrent.Rank)
				}
				control := get("ZZZCONTROL")
				if len(solarFiendTierPayouts(control)) != 0 {
					t.Fatalf("control unexpectedly earned a tier: %v", solarFiendTierPayouts(control))
				}
				if delta := r.Torrent.Rank - control.Torrent.Rank; delta != tc.points {
					t.Errorf("rank - unclassified control = %+d, want %+d", delta, tc.points)
				}

				for _, variantGroup := range []string{strings.ToUpper(tc.group), strings.ToLower(tc.group)} {
					p := append(append([]hhwebCand{}, tc.pad...), hhwebCand{title: title(variantGroup)})
					v := solarFiendKept(t, variant, profile, webT2MovieReq, p, title(variantGroup))
					if v.Torrent.Rank != r.Torrent.Rank || solarFiendTierPayouts(v)[tc.tier] != tc.points {
						t.Errorf("case variant %q: rank=%d payouts=%v, want rank %d with %s +%d",
							variantGroup, v.Torrent.Rank, solarFiendTierPayouts(v), r.Torrent.Rank, tc.tier, tc.points)
					}
				}

				// Near-misses and Solar/Fiend-in-the-title releases from another group.
				negatives := []string{
					title(tc.group + "X"),
					title("X" + tc.group),
					title(tc.group + "2"),
					webT2Movie(tc.res, tc.source, "H264", "GRP"),
				}
				if strings.HasPrefix(tc.name, "SoLaR") {
					negatives = append(negatives,
						fmt.Sprintf("Solar.Opposites.2020.%s.%s.DDP5.1.H264-GRP", tc.res, tc.source),
						fmt.Sprintf("Example.Solar.Movie.2020.%s.%s.DDP5.1.H264-GRP", tc.res, tc.source),
					)
				} else {
					negatives = append(negatives,
						fmt.Sprintf("Fiend.2020.%s.%s.DDP5.1.H264-GRP", tc.res, tc.source),
						fmt.Sprintf("Example.Fiend.Movie.2020.%s.%s.DDP5.1.H264-GRP", tc.res, tc.source),
					)
				}
				for _, neg := range negatives {
					p := append(append([]hhwebCand{}, tc.pad...), hhwebCand{title: neg})
					n := solarFiendKept(t, variant, profile, webT2MovieReq, p, neg)
					if got := solarFiendTierPayouts(n); len(got) != 0 {
						t.Errorf("%q unexpectedly earned tier payouts %v", neg, got)
					}
				}
			})
		}
	}
}

// TestVidhinSolarFiendTierFamilyAndKindScoping: each group earns only its own
// tier family and only for Movies. Wrong source/resolution shapes, remuxes
// and Series requests carry no tier payout at all (Anime kinds are covered by
// the Trusted Define test).
func TestVidhinSolarFiendTierFamilyAndKindScoping(t *testing.T) {
	anchor2160Remux := hhwebCand{title: "Example.Movie.2020.2160p.BluRay.REMUX-ANCHOR"}
	cases := []struct {
		name string
		req  ranking.Request
		pool []hhwebCand
		// title is the subject; wantTier is "" for no tier payout.
		title    string
		wantTier string
	}{
		{"SoLaR 1080p WEB-DL has no tier", webT2MovieReq, nil, webT2Movie("1080p", "AMZN.WEB-DL", "H264", solarHDT2Group), ""},
		{"SoLaR 2160p WEB-DL has no tier", webT2MovieReq, nil, webT2Movie("2160p", "AMZN.WEB-DL", "H264", solarUHDT2Group), ""},
		{"SoLaR 1080p remux has no tier", webT2MovieReq, nil, webT2Movie("1080p", "BluRay.REMUX", "AVC", solarHDT2Group), ""},
		{"SoLaR 720p BluRay is HD T2", webT2MovieReq, nil, webT2Movie("720p", "BluRay", "H264", solarHDT2Group), "Movies HD BluRay T2"},
		{"FIEND 1080p BluRay has no tier", webT2MovieReq, nil, webT2Movie("1080p", "BluRay", "H264", fiendWebT3Group), ""},
		{"FIEND 2160p WEB-DL is WEB T3", webT2MovieReq, nil, webT2Movie("2160p", "AMZN.WEB-DL", "H265", fiendWebT3Group), "Movies WEB T3"},
		{"FIEND 1080p WEBRip has no tier", webT2MovieReq, nil, webT2Movie("1080p", "WEBRip", "H264", fiendWebT3Group), ""},
		{"FIEND 2160p BluRay has no tier", webT2MovieReq, []hhwebCand{anchor2160Remux}, webT2Movie("2160p", "BluRay", "H265", fiendWebT3Group), ""},
		{"Series SoLaR 1080p BluRay has no tier", webT2SeriesReq, nil, webT2Series("1080p", "BluRay", "H264", solarHDT2Group), ""},
		{"Series SoLaR 2160p BluRay has no tier", webT2SeriesReq, []hhwebCand{anchor2160Remux}, webT2Series("2160p", "BluRay", "H265", solarUHDT2Group), ""},
		{"Series FIEND WEB-DL has no tier", webT2SeriesReq, nil, webT2Series("1080p", "AMZN.WEB-DL", "H264", fiendWebT3Group), ""},
	}
	for variant, profile := range solarFiendProfiles(t) {
		for _, tc := range cases {
			t.Run(variant+"/"+tc.name, func(t *testing.T) {
				pool := append(append([]hhwebCand{}, tc.pool...), hhwebCand{title: tc.title})
				// A 2160p BluRay subject that is not tier-exempt would be rejected by
				// "Reject bad 4K BluRay"; the remux anchor keeps it scoreable.
				r := solarFiendKept(t, variant, profile, tc.req, pool, tc.title)
				got := solarFiendTierPayouts(r)
				if tc.wantTier == "" {
					if len(got) != 0 {
						t.Errorf("tier payouts = %v, want none", got)
					}
					return
				}
				if len(got) != 1 || got[tc.wantTier] == 0 {
					t.Errorf("tier payouts = %v, want exactly %s", got, tc.wantTier)
				}
			})
		}
	}
}

// TestVidhinSolarFiendReject4KBluRay: "Reject bad 4K BluRay" exempts a 2160p
// BluRay from SoLaR (UHD BluRay T2) but still rejects an unclassified control
// and FIEND (a WEB tier, not a UHD BluRay tier). The exemption is pool-wide,
// so each subject runs in its own pool.
func TestVidhinSolarFiendReject4KBluRay(t *testing.T) {
	const rule = "Reject bad 4K BluRay"
	for variant, profile := range solarFiendProfiles(t) {
		t.Run(variant, func(t *testing.T) {
			apply := func(title string) ranking.Result {
				r, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: title}}, title)
				if !ok {
					t.Fatalf("%q missing from results", title)
				}
				return r
			}
			solar := webT2Movie("2160p", "BluRay", "H265", solarUHDT2Group)
			if r := apply(solar); !r.Torrent.Fetch {
				t.Errorf("%q rejected %v, want exempt via Movies UHD BluRay T2 Groups", solar, r.Torrent.Rejections)
			}
			for _, group := range []string{"ZZZCONTROL", fiendWebT3Group, qoqHDOnlyGroup} {
				title := webT2Movie("2160p", "BluRay", "H265", group)
				if r := apply(title); !solarFiendRejectedBy(r, rule) {
					t.Errorf("%q: fetch=%v rejections=%v, want %s", title, r.Torrent.Fetch, r.Torrent.Rejections, rule)
				}
			}
		})
	}
}

// solarFiendUnknownPool returns seven known-resolution+quality peers (the
// rule needs more than six) with distinct groups.
func solarFiendUnknownPool(mk func(i int) string) []hhwebCand {
	var pool []hhwebCand
	for i := 0; i < 7; i++ {
		pool = append(pool, hhwebCand{title: mk(i)})
	}
	return pool
}

// TestVidhinSolarFiendUnknownResolution: a dense pool rejects weak,
// resolution-less metadata via "Unknown resolution"; trusted Movie groups are
// exempt while the equivalent unclassified control is not, and the exemption
// does not leak to Series.
func TestVidhinSolarFiendUnknownResolution(t *testing.T) {
	const rule = "Unknown resolution"
	peers := func(i int) string { return fmt.Sprintf("Example.Movie.2020.1080p.WEB-DL.H264-PEER%d", i) }
	seriesPeers := func(i int) string { return fmt.Sprintf("Example.Show.S01E01.1080p.WEB-DL.H264-PEER%d", i) }

	for variant, profile := range solarFiendProfiles(t) {
		for _, g := range []struct{ label, group string }{
			{"SoLaR HD T2", solarHDT2Group}, {"SoLaR UHD T2", solarUHDT2Group}, {"FIEND WEB T3", fiendWebT3Group},
		} {
			group := g.group
			t.Run(variant+"/Movie "+g.label, func(t *testing.T) {
				title := "Example.Movie.2020-" + group
				control := "Example.Movie.2020-ZZZCONTROL"
				pool := append(solarFiendUnknownPool(peers), hhwebCand{title: title}, hhwebCand{title: control})

				c, ok := webT2Apply(profile, webT2MovieReq, pool, control)
				if !ok || !solarFiendRejectedBy(c, rule) {
					t.Fatalf("control %q: found=%v fetch=%v rejections=%v, want %s (fixture would not exercise the rule)", control, ok, c.Torrent.Fetch, c.Torrent.Rejections, rule)
				}
				r, ok := webT2Apply(profile, webT2MovieReq, pool, title)
				if !ok || !r.Torrent.Fetch {
					t.Errorf("%q rejected %v, want trusted exemption from %s", title, r.Torrent.Rejections, rule)
				}
			})

			t.Run(variant+"/Series "+g.label+" not exempt", func(t *testing.T) {
				title := "Example.Show.S01E01-" + group
				pool := append(solarFiendUnknownPool(seriesPeers), hhwebCand{title: title})
				r, ok := webT2Apply(profile, webT2SeriesReq, pool, title)
				if !ok || !solarFiendRejectedBy(r, rule) {
					t.Errorf("%q: found=%v fetch=%v rejections=%v, want %s (Movie-only trust)", title, ok, r.Torrent.Fetch, r.Torrent.Rejections, rule)
				}
			})
		}
	}
}

// TestVidhinSolarFiendUpscaleGuard: SoLaR (Movies UHD BluRay T2) exempts a
// 2160p BluRay and FIEND (Movies WEB T3) a 2160p WEB-DL from "Reject suspicious
// 4K upscale" when only a 1080p remux exists. Each subject and control runs in
// its own pool (the exemption is pool-wide); a trusted HD-only group and a
// Series FIEND release get no exemption.
func TestVidhinSolarFiendUpscaleGuard(t *testing.T) {
	const rule = "Reject suspicious 4K upscale"
	movieAnchor := "Example.Movie.2020.1080p.BluRay.REMUX-ANCHOR"
	seriesAnchor := "Example.Show.S01E01.1080p.BluRay.REMUX-ANCHOR"
	for variant, profile := range solarFiendProfiles(t) {
		t.Run(variant, func(t *testing.T) {
			movie := func(group string) string { return webT2Movie("2160p", "WEB-DL", "H265", group) }
			series := webT2Series("2160p", "WEB-DL", "H265", fiendWebT3Group)

			control := movie("ZZZCONTROL")
			c, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: movieAnchor}, {title: control}}, control)
			if !ok || !solarFiendRejectedBy(c, rule) {
				t.Fatalf("control %q: fetch=%v rejections=%v, want %s (fixture would not exercise the rule)", control, c.Torrent.Fetch, c.Torrent.Rejections, rule)
			}
			// SoLaR's UHD BluRay T2 membership exempts a 2160p BluRay in its own pool (no FIEND or
			// other tier member can exempt it). The unclassified 2160p BluRay control in the same
			// shape must be rejected by this rule, so the fixture exercises the UHD clause.
			uhd := webT2Movie("2160p", "BluRay", "H265", solarUHDT2Group)
			uhdControl := webT2Movie("2160p", "BluRay", "H265", "ZZZCONTROL")
			if r, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: movieAnchor}, {title: uhdControl}}, uhdControl); !ok || !solarFiendRejectedBy(r, rule) {
				t.Fatalf("UHD control %q: fetch=%v rejections=%v, want %s (fixture would not exercise the rule)", uhdControl, r.Torrent.Fetch, r.Torrent.Rejections, rule)
			}
			// Assert on this rule only: "Reject bad 4K BluRay" shares the UHD T2 clause and is covered
			// by TestVidhinSolarFiendReject4KBluRay.
			if r, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: movieAnchor}, {title: uhd}}, uhd); !ok || slices.Contains(r.Torrent.Rejections, diag.RuleRejectionPrefix+rule) {
				t.Errorf("%q rejections=%v, want no %s rejection (exempt via Movies UHD BluRay T2 Groups)", uhd, r.Torrent.Rejections, rule)
			}
			// HD BluRay T2 is not UHD BluRay T2: a trusted HD-only group's 2160p BluRay (same shape
			// as the SoLaR case, own pool) is still rejected by this rule, so the guard cannot be
			// satisfied by the HD list in place of the UHD list.
			qoqUHD := webT2Movie("2160p", "BluRay", "H265", qoqHDOnlyGroup)
			if q, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: movieAnchor}, {title: qoqUHD}}, qoqUHD); !ok || !solarFiendRejectedBy(q, rule) {
				t.Errorf("trusted HD-only %q: fetch=%v rejections=%v, want %s", qoqUHD, q.Torrent.Fetch, q.Torrent.Rejections, rule)
			}
			// Trusted Movie group outside every listed UHD/WEB tier: still rejected, so the
			// guard exempts its tier lists and not all trusted groups.
			qoq := movie(qoqHDOnlyGroup)
			if q, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: movieAnchor}, {title: qoq}}, qoq); !ok || !solarFiendRejectedBy(q, rule) {
				t.Errorf("trusted HD-only %q: fetch=%v rejections=%v, want %s", qoq, q.Torrent.Fetch, q.Torrent.Rejections, rule)
			}
			fiend := movie(fiendWebT3Group)
			if r, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: movieAnchor}, {title: fiend}}, fiend); !ok || !r.Torrent.Fetch {
				t.Errorf("%q rejected %v, want exempt via Movies WEB T3 Groups", fiend, r.Torrent.Rejections)
			}
			if r, ok := webT2Apply(profile, webT2SeriesReq, []hhwebCand{{title: seriesAnchor}, {title: series}}, series); !ok || !solarFiendRejectedBy(r, rule) {
				t.Errorf("Series %q: fetch=%v rejections=%v, want %s (Movie-only trust)", series, r.Torrent.Fetch, r.Torrent.Rejections, rule)
			}
		})
	}
}

// TestVidhinSolarFiendAdaptiveHDx265: a trusted Movie SoLaR 1080p x265 BluRay
// survives "Adaptive HD x265" in a pool of more than six 1080p AVC peers while
// the unclassified control is rejected; the same shape as Series is rejected
// because SoLaR is not trusted there.
func TestVidhinSolarFiendAdaptiveHDx265(t *testing.T) {
	const rule = "Adaptive HD x265"
	for variant, profile := range solarFiendProfiles(t) {
		t.Run(variant+"/Movie", func(t *testing.T) {
			pool := solarFiendUnknownPool(func(i int) string { return webT2Movie("1080p", "WEB-DL", "H264", fmt.Sprintf("PEER%d", i)) })
			title := webT2Movie("1080p", "BluRay", "x265", solarHDT2Group)
			control := webT2Movie("1080p", "BluRay", "x265", "ZZZCONTROL")
			pool = append(pool, hhwebCand{title: title}, hhwebCand{title: control})

			c, ok := webT2Apply(profile, webT2MovieReq, pool, control)
			if !ok || !solarFiendRejectedBy(c, rule) {
				t.Fatalf("control %q: fetch=%v rejections=%v, want %s (fixture would not exercise the rule)", control, c.Torrent.Fetch, c.Torrent.Rejections, rule)
			}
			if r, ok := webT2Apply(profile, webT2MovieReq, pool, title); !ok || !r.Torrent.Fetch {
				t.Errorf("%q rejected %v, want trusted exemption from %s", title, r.Torrent.Rejections, rule)
			}
		})

		t.Run(variant+"/Series not exempt", func(t *testing.T) {
			pool := solarFiendUnknownPool(func(i int) string { return webT2Series("1080p", "WEB-DL", "H264", fmt.Sprintf("PEER%d", i)) })
			title := webT2Series("1080p", "BluRay", "x265", solarHDT2Group)
			pool = append(pool, hhwebCand{title: title})
			if r, ok := webT2Apply(profile, webT2SeriesReq, pool, title); !ok || !solarFiendRejectedBy(r, rule) {
				t.Errorf("Series %q: fetch=%v rejections=%v, want %s (Movie-only trust)", title, r.Torrent.Fetch, r.Torrent.Rejections, rule)
			}
		})
	}
}

// TestVidhinSolarFiendRejectionMatcher: solarFiendRejectedBy compares the exact
// rule identity. The real engine's representation is checked at runtime, then
// similarly named or differently formatted rejections are shown not to match.
func TestVidhinSolarFiendRejectionMatcher(t *testing.T) {
	const rule = "Reject bad 4K BluRay"
	title := webT2Movie("2160p", "BluRay", "H265", "ZZZCONTROL")
	for variant, profile := range solarFiendProfiles(t) {
		t.Run(variant+"/real engine format", func(t *testing.T) {
			r, ok := webT2Apply(profile, webT2MovieReq, []hhwebCand{{title: title}}, title)
			if !ok || r.Torrent.Fetch {
				t.Fatalf("control %q not rejected (found=%v)", title, ok)
			}
			if !slices.Contains(r.Torrent.Rejections, "rule: "+rule) || !solarFiendRejectedBy(r, rule) {
				t.Errorf("rejections=%q, want the exact entry %q", r.Torrent.Rejections, "rule: "+rule)
			}
		})
	}
	mk := func(fetch bool, rejections ...string) ranking.Result {
		var r ranking.Result
		r.Torrent.Fetch, r.Torrent.Rejections = fetch, rejections
		return r
	}
	for _, tc := range []struct {
		name string
		r    ranking.Result
		want bool
	}{
		{"exact", mk(false, "rule: "+rule), true},
		{"exact among others", mk(false, "rule: Other", "rule: "+rule), true},
		{"similarly named (legacy)", mk(false, "rule: "+rule+" (legacy)"), false},
		{"longer name", mk(false, "rule: "+rule+" v2"), false},
		{"prefix of a longer name", mk(false, "rule: X "+rule), false},
		{"no rule prefix", mk(false, rule), false},
		{"limit-style suffix", mk(false, "rule: "+rule+" (over the limit of 3)"), false},
		{"exact but candidate kept", mk(true, "rule: "+rule), false},
		{"no rejections", mk(false), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := solarFiendRejectedBy(tc.r, rule); got != tc.want {
				t.Errorf("solarFiendRejectedBy = %v, want %v for %q (fetch=%v)", got, tc.want, tc.r.Torrent.Rejections, tc.r.Torrent.Fetch)
			}
		})
	}
}
