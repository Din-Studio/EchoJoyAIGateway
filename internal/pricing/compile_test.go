package pricing

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestScopeKeyBuildersProduceCanonicalKeys(t *testing.T) {
	tests := []struct {
		name    string
		build   func() (string, error)
		want    string
		wantErr bool
	}{
		{name: "provider", build: func() (string, error) { return ProviderScopeKey("openai") }, want: "provider:openai"},
		{name: "provider dotted slug", build: func() (string, error) { return ProviderScopeKey("wafer.ai") }, want: "provider:wafer.ai"},
		{name: "provider hyphenated slug", build: func() (string, error) { return ProviderScopeKey("amazon-bedrock") }, want: "provider:amazon-bedrock"},
		{name: "group", build: func() (string, error) { return GroupScopeKey(42) }, want: "group:42"},
		{name: "zero group", build: func() (string, error) { return GroupScopeKey(0) }, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := test.build()
			if (err != nil) != test.wantErr || got != test.want {
				t.Fatalf("scope builder = %q, %v, want %q, error=%t", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestProviderScopeKeyRejectsNonCanonicalProviderIDs(t *testing.T) {
	for _, providerID := range []string{
		"", "OpenAI", "open:ai", " openai", "openai ", "open ai", ".openai", "openai.",
		"open..ai", "open-_ai", "open_ai", "openai\n", strings.Repeat("a", 247),
	} {
		t.Run(providerID, func(t *testing.T) {
			if key, err := ProviderScopeKey(providerID); err == nil {
				t.Fatalf("ProviderScopeKey(%q) = %q, want error", providerID, key)
			}
		})
	}
}

func TestNewTableRequiresExactChannelModelIdentity(t *testing.T) {
	firstRule := Rule{Identity: Identity{ChannelID: "openai", ModelID: "shared-model"}}
	secondRule := Rule{Identity: Identity{ChannelID: "azure-openai", ModelID: "shared-model"}}
	table := mustTable(t, firstRule, secondRule)

	for _, identity := range []Identity{firstRule.Identity, secondRule.Identity} {
		if got, ok := table.Lookup(identity); !ok || got.Identity != identity {
			t.Fatalf("Lookup(%#v) = %#v, %t, want exact hit", identity, got, ok)
		}
	}
	for _, identity := range []Identity{
		{ChannelID: "anthropic", ModelID: "shared-model"},
		{ChannelID: "openai", ModelID: "shared-model-preview"},
	} {
		if got, ok := table.Lookup(identity); ok {
			t.Fatalf("Lookup(%#v) = %#v, true, want exact miss", identity, got)
		}
	}
}

func TestTableLookupClientReturnsClonedRuleAndNeverFallsBackToUpstream(t *testing.T) {
	var nilTable *Table
	if got, ok := nilTable.LookupClient("gpt-4o"); ok || got.ClientModel != "" {
		t.Fatalf("nil LookupClient() = %#v, %t; want empty, false", got, ok)
	}

	table, err := NewTableWithClientRules(
		[]Rule{{
			Identity: Identity{ChannelID: "openai", ModelID: "upstream-only"},
			Prices:   Prices{Input: Price{NanoUSDPerMillion: 5_000_000_000, Set: true}},
		}},
		[]ClientRule{{
			ClientModel: "public-model",
			Prices: Prices{
				Input:  Price{NanoUSDPerMillion: 2_000_000_000, Set: true},
				Output: Price{NanoUSDPerMillion: 8_000_000_000, Set: true},
			},
			ContextTiers: []ContextTier{{
				InputThresholdTokens: 128_000,
				Prices:               Prices{Input: Price{NanoUSDPerMillion: 4_000_000_000, Set: true}},
			}},
			ModeSchedules: map[Mode]Schedule{
				ModeFast: {Prices: Prices{Input: Price{NanoUSDPerMillion: 3_000_000_000, Set: true}}},
			},
		}},
	)
	if err != nil {
		t.Fatalf("NewTableWithClientRules() error = %v", err)
	}

	if _, ok := table.LookupClient("upstream-only"); ok {
		t.Fatal("LookupClient() unexpectedly returned upstream-only rule")
	}

	got, ok := table.LookupClient("public-model")
	if !ok || got.ClientModel != "public-model" || got.Prices.Input.NanoUSDPerMillion != 2_000_000_000 ||
		len(got.ContextTiers) != 1 || got.ModeSchedules[ModeFast].Prices.Input.NanoUSDPerMillion != 3_000_000_000 {
		t.Fatalf("LookupClient(public-model) = %#v, %t", got, ok)
	}

	// Mutating the returned copy must not affect the table.
	got.ContextTiers[0].InputThresholdTokens = 999
	delete(got.ModeSchedules, ModeFast)
	reloaded, ok := table.LookupClient("public-model")
	if !ok || reloaded.ContextTiers[0].InputThresholdTokens != 128_000 || len(reloaded.ModeSchedules) != 1 {
		t.Fatalf("LookupClient() returned aliased state: %#v", reloaded)
	}
}

func TestNewTableRejectsInvalidIdentityAndDuplicates(t *testing.T) {
	valid := Identity{ChannelID: "openai", ModelID: "gpt-4.1"}
	invalid := []Identity{
		{},
		{ChannelID: "", ModelID: "gpt-4.1"},
		{ChannelID: " openai", ModelID: "gpt-4.1"},
		{ChannelID: "openai ", ModelID: "gpt-4.1"},
		{ChannelID: "openai\n", ModelID: "gpt-4.1"},
		{ChannelID: strings.Repeat("c", 65), ModelID: "gpt-4.1"},
		{ChannelID: "openai", ModelID: ""},
		{ChannelID: "openai", ModelID: " gpt-4.1"},
		{ChannelID: "openai", ModelID: "gpt-4.1 "},
		{ChannelID: "openai", ModelID: "gpt-4.1\n"},
		{ChannelID: "openai", ModelID: strings.Repeat("m", 256)},
	}
	for _, identity := range invalid {
		t.Run(identity.ModelID, func(t *testing.T) {
			if _, err := NewTable([]Rule{{Identity: identity}}); err == nil {
				t.Fatalf("NewTable() accepted invalid identity %#v", identity)
			}
		})
	}

	if _, err := NewTable([]Rule{{Identity: valid}, {Identity: valid, IsManual: true}}); err == nil {
		t.Fatal("NewTable() accepted duplicate exact identity")
	} else if !strings.Contains(err.Error(), valid.ChannelID) || !strings.Contains(err.Error(), valid.ModelID) {
		t.Fatalf("duplicate error %q does not identify channel and model", err)
	}
}

func TestNewTableAllowsRepeatedModelIDAcrossChannels(t *testing.T) {
	rules := []Rule{
		{Identity: Identity{ChannelID: "openai", ModelID: "shared-model"}},
		{Identity: Identity{ChannelID: "azure-openai", ModelID: "shared-model"}},
	}
	table, err := NewTable(rules)
	if err != nil {
		t.Fatalf("NewTable() error = %v", err)
	}
	for _, rule := range rules {
		if got, ok := table.Lookup(rule.Identity); !ok || got.Identity != rule.Identity {
			t.Fatalf("Lookup(%#v) = %#v, %t", rule.Identity, got, ok)
		}
	}
	if _, ok := table.Lookup(Identity{ChannelID: "anthropic", ModelID: "shared-model"}); ok {
		t.Fatal("Lookup() matched a model from another channel")
	}
}

func TestNewTableRejectsDuplicateChannelModelIdentity(t *testing.T) {
	identity := Identity{ChannelID: "openai", ModelID: "shared-model"}
	_, err := NewTable([]Rule{
		{Identity: identity},
		{Identity: identity},
	})
	if err == nil {
		t.Fatal("NewTable() accepted duplicate channel/model identity")
	}
}

func TestNewTableValidatesPricesAndContextTiers(t *testing.T) {
	identity := Identity{ChannelID: "openai", ModelID: "gpt-4.1"}
	tests := []struct {
		name string
		rule Rule
	}{
		{name: "negative set price", rule: Rule{Identity: identity, Prices: Prices{Input: Price{NanoUSDPerMillion: -1, Set: true}}}},
		{name: "negative hidden price", rule: Rule{Identity: identity, Prices: Prices{Output: Price{NanoUSDPerMillion: -1}}}},
		{name: "negative tier threshold", rule: Rule{Identity: identity, ContextTiers: []ContextTier{{InputThresholdTokens: -1, Prices: Prices{Input: fixedPrice(1)}}}}},
		{name: "tier without price", rule: Rule{Identity: identity, ContextTiers: []ContextTier{{InputThresholdTokens: 0}}}},
		{name: "duplicate tier threshold", rule: Rule{Identity: identity, ContextTiers: []ContextTier{{InputThresholdTokens: 1, Prices: Prices{Input: fixedPrice(1)}}, {InputThresholdTokens: 1, Prices: Prices{Output: fixedPrice(1)}}}}},
		{name: "decreasing tier threshold", rule: Rule{Identity: identity, ContextTiers: []ContextTier{{InputThresholdTokens: 2, Prices: Prices{Input: fixedPrice(1)}}, {InputThresholdTokens: 1, Prices: Prices{Output: fixedPrice(1)}}}}},
		{name: "negative hidden tier price", rule: Rule{Identity: identity, ContextTiers: []ContextTier{{InputThresholdTokens: 0, Prices: Prices{CacheWrite: Price{NanoUSDPerMillion: -1}}}}}},
		{name: "standard duplicated as mode", rule: Rule{Identity: identity, ModeSchedules: map[Mode]Schedule{ModeStandard: {Prices: Prices{Input: fixedPrice(1)}}}}},
		{name: "invalid mode key", rule: Rule{Identity: identity, ModeSchedules: map[Mode]Schedule{Mode("Fast Mode"): {Prices: Prices{Input: fixedPrice(1)}}}}},
		{name: "mode without price", rule: Rule{Identity: identity, ModeSchedules: map[Mode]Schedule{ModeFast: {}}}},
		{name: "negative mode price", rule: Rule{Identity: identity, ModeSchedules: map[Mode]Schedule{ModeFast: {Prices: Prices{Input: Price{NanoUSDPerMillion: -1}}}}}},
		{
			name: "Fast mode tier",
			rule: Rule{
				Identity: identity,
				ModeSchedules: map[Mode]Schedule{
					ModeFast: {
						Prices: Prices{Input: fixedPrice(1)},
						ContextTiers: []ContextTier{{
							InputThresholdTokens: 1,
							Prices:               Prices{Input: fixedPrice(2)},
						}},
					},
				},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewTable([]Rule{test.rule}); err == nil {
				t.Fatal("NewTable() accepted invalid rule")
			}
		})
	}

	for _, rule := range []Rule{
		{Identity: identity},
		{Identity: identity, Prices: Prices{Input: fixedPrice(0)}},
		{Identity: identity, ContextTiers: []ContextTier{{InputThresholdTokens: 0, Prices: Prices{Input: fixedPrice(0)}}}},
		{Identity: identity, ModeSchedules: map[Mode]Schedule{ModeFast: {Prices: Prices{Input: fixedPrice(0)}}}},
	} {
		if _, err := NewTable([]Rule{rule}); err != nil {
			t.Fatalf("NewTable() rejected valid rule %#v: %v", rule, err)
		}
	}
}

func TestTableDeepClonesConstructionAndLookup(t *testing.T) {
	rules := []Rule{{
		Identity: Identity{ChannelID: "anthropic", ModelID: "claude:3_5/model"},
		Prices:   Prices{Input: fixedPrice(1)},
		ContextTiers: []ContextTier{{
			InputThresholdTokens: 100,
			Prices:               Prices{Output: fixedPrice(2)},
		}},
		ModeSchedules: map[Mode]Schedule{Mode("priority"): {Prices: Prices{Input: fixedPrice(3)}, ContextTiers: []ContextTier{{InputThresholdTokens: 10, Prices: Prices{Input: fixedPrice(4)}}}}},
		IsManual:      true,
	}}
	want := rules[0]
	want.ContextTiers = append([]ContextTier(nil), rules[0].ContextTiers...)
	want.ModeSchedules = map[Mode]Schedule{Mode("priority"): rules[0].ModeSchedules[Mode("priority")]}
	prioritySchedule := want.ModeSchedules[Mode("priority")]
	prioritySchedule.ContextTiers = append([]ContextTier(nil), prioritySchedule.ContextTiers...)
	want.ModeSchedules[Mode("priority")] = prioritySchedule
	table := mustTable(t, rules...)

	rules[0].Prices.Input = fixedPrice(99)
	rules[0].ContextTiers[0].InputThresholdTokens = math.MaxInt64
	rules[0].ContextTiers[0].Prices.Output = fixedPrice(99)
	rules[0].ModeSchedules[Mode("priority")] = Schedule{Prices: Prices{Input: fixedPrice(99)}}

	first, ok := table.Lookup(want.Identity)
	if !ok || !reflect.DeepEqual(first, want) {
		t.Fatalf("first Lookup() = %#v, %t, want %#v", first, ok, want)
	}
	first.ContextTiers[0].Prices.Output = fixedPrice(77)
	first.ModeSchedules[Mode("priority")] = Schedule{Prices: Prices{Input: fixedPrice(77)}}
	second, ok := table.Lookup(want.Identity)
	if !ok || !reflect.DeepEqual(second, want) {
		t.Fatalf("second Lookup() = %#v, %t, want immutable %#v", second, ok, want)
	}
}

func mustTable(t *testing.T, rules ...Rule) *Table {
	t.Helper()
	table, err := NewTable(rules)
	if err != nil {
		t.Fatalf("NewTable() error = %v", err)
	}
	return table
}

func fixedPrice(value NanoUSD) Price {
	return Price{NanoUSDPerMillion: value, Set: true}
}
