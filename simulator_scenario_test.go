package deploykit_test

import (
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

type scenario struct {
	seed      uint64
	stateless bool
	events    []simEvent
	faults    map[string]simFault
}

type simEvent struct {
	at   time.Duration
	kind simEventKind
	arg  string
	last time.Duration
}

type simEventKind string

const (
	simDeploy     simEventKind = "deploy"
	simStop       simEventKind = "stop"
	simStart      simEventKind = "start"
	simAgentCrash simEventKind = "agent crash"
	simReboot     simEventKind = "reboot"
	simDockerAway simEventKind = "docker away"
	simDiskFull   simEventKind = "disk full"
	simKill       simEventKind = "kill"
	simPrune      simEventKind = "prune"
)

type simFault string

const (
	simCallFails  simFault = "call fails"
	simAnswerLost simFault = "answer lost"
)

func randomScenario(seed uint64) scenario {
	rnd := rand.New(rand.NewPCG(seed, 1))
	upTo := func(seconds int) time.Duration { return time.Duration(rnd.IntN(1000*seconds)) * time.Millisecond }
	images := []string{"shop:a", "shop:b", "shop:badweb", "shop:badworker", "shop:badmigrate", "shop:slow"}
	usualGaps := []time.Duration{2 * time.Second, 20 * time.Second, 5 * time.Minute}

	s := scenario{seed: seed, events: []simEvent{{kind: simDeploy, arg: "shop:1"}}, faults: map[string]simFault{}}
	image := "shop:1"
	at := time.Duration(0)
	for range 2 + rnd.IntN(7) {
		at += time.Duration(rnd.ExpFloat64() * float64(usualGaps[rnd.IntN(len(usualGaps))])).Round(time.Millisecond)
		e := simEvent{at: at}
		switch rnd.IntN(13) {
		case 0, 1, 2, 3:
			if isRetry := rnd.IntN(3) == 0; !isRetry {
				image = images[rnd.IntN(len(images))]
			}
			e.kind, e.arg = simDeploy, image
		case 4:
			e.kind = simStop
		case 5:
			e.kind = simStart
		case 6, 7:
			e.kind, e.last = simAgentCrash, upTo(20)
		case 8:
			e.kind, e.last = simReboot, 5*time.Second+upTo(20)
		case 9:
			e.kind, e.last = simDockerAway, upTo(60)
		case 10:
			e.kind, e.last = simDiskFull, upTo(600)
		case 11:
			e.kind, e.arg = simKill, []string{"db", "web", "worker"}[rnd.IntN(3)]
		case 12:
			e.kind = simPrune
		}
		s.events = append(s.events, e)
	}
	for range rnd.IntN(4) {
		s.faults[randomCall(rnd)] = []simFault{simCallFails, simAnswerLost}[rnd.IntN(2)]
	}
	s.stateless = rnd.IntN(2) == 0
	if rnd.IntN(3) == 0 {
		call := []string{"create the proxy", "start the proxy", "join the app's network", "load routes", "load routes", "load routes"}[rnd.IntN(6)]
		s.faults[simCall(call, 1+rnd.IntN(5))] = []simFault{simCallFails, simAnswerLost}[rnd.IntN(2)]
	}
	return s
}

func randomCall(rnd *rand.Rand) string {
	name := []string{"db", "web", "worker", "migrate"}[rnd.IntN(4)]
	verb := []string{"save record", "create", "start", "stop", "delete"}[rnd.IntN(5)]
	switch verb {
	case "save record":
		return simCall(verb, 1+rnd.IntN(12))
	case "create":
		return simCall(verb+" "+name, 1+rnd.IntN(4))
	}
	return simCall(fmt.Sprintf("%s %s-%d", verb, name, 1+rnd.IntN(3)), 1+rnd.IntN(2))
}

func simCall(action string, nth int) string { return fmt.Sprintf("%s #%d", action, nth) }

func (s scenario) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "scenario{seed: %d, stateless: %t, events: []simEvent{\n", s.seed, s.stateless)
	for _, e := range s.events {
		fmt.Fprintf(&b, "\t{%d * time.Millisecond, %q, %q, %d * time.Millisecond},\n", e.at.Milliseconds(), e.kind, e.arg, e.last.Milliseconds())
	}
	b.WriteString("}, faults: map[string]simFault{\n")
	for _, call := range slices.Sorted(maps.Keys(s.faults)) {
		fmt.Fprintf(&b, "\t%q: %q,\n", call, s.faults[call])
	}
	b.WriteString("}}")
	return b.String()
}

func (s scenario) chance(of string) float64 {
	h := fnv.New64a()
	fmt.Fprint(h, s.seed, " ", of)
	return rand.New(rand.NewPCG(s.seed, h.Sum64())).Float64()
}

func (s scenario) between(least, most time.Duration, what string) time.Duration {
	mostlyShort := math.Pow(s.chance(what), 4)
	return s.offBeat(least+time.Duration(mostlyShort*float64(most-least)), what)
}

func (s scenario) offBeat(d time.Duration, what string) time.Duration {
	return d + time.Duration(s.chance("off beat "+what)*float64(time.Millisecond))
}

func (s scenario) shrink(stillBreaks func(scenario) bool) scenario {
	for shrunk := true; shrunk; {
		shrunk = false
		for i := len(s.events) - 1; i > 0; i-- {
			smaller := s
			smaller.events = slices.Delete(slices.Clone(s.events), i, i+1)
			if stillBreaks(smaller) {
				s, shrunk = smaller, true
			}
		}
		for _, call := range slices.Sorted(maps.Keys(s.faults)) {
			smaller := s
			smaller.faults = maps.Clone(s.faults)
			delete(smaller.faults, call)
			if stillBreaks(smaller) {
				s, shrunk = smaller, true
			}
		}
	}
	return s
}
