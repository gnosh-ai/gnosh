package improve

// What a run spends, in dollars, at the list prices of Anthropic's API
// (the Claude API's model table, cached 3 November 2026): per million
// tokens read, written, read from the prompt cache and written to it.
// gnosh keeps no price list of its own (/cost says so), so the cap of
// gnosh's work on itself carries the prices of the hosted models that may
// review; the machine's own model, which proposes, costs nothing. A
// cache write is counted at the one-hour price, twice the price of input:
// gnosh asks for that lifetime on some requests, and a cap had better
// count too much than too little.

// price is one model's list price, in dollars per million tokens.
type price struct{ in, out, cacheRead float64 }

// prices are the list prices of the models gnosh's work on itself may use,
// by model id.
var prices = map[string]price{
	"claude-fable-5-2":  {in: 8, out: 40, cacheRead: 0.20},
	"claude-mythos-5-2": {in: 8, out: 40, cacheRead: 0.20},
	"claude-opus-5-5":   {in: 4, out: 20, cacheRead: 0.20},
	"claude-sonnet-5-5": {in: 2, out: 10, cacheRead: 0.10},
	"claude-fable-5-1":  {in: 10, out: 50, cacheRead: 0.25},
	"claude-opus-5":     {in: 5, out: 25, cacheRead: 0.50},
	"claude-opus-4-8":   {in: 5, out: 25, cacheRead: 0.50},
}

// Usage is the tokens of one or more model requests.
type Usage struct {
	Input      int `json:"input_tokens"`
	Output     int `json:"output_tokens"`
	CacheWrite int `json:"cache_creation_input_tokens"`
	CacheRead  int `json:"cache_read_input_tokens"`
}

// Priced reports whether the model ref has a list price: a model the cap
// counts. The model that reviews must have one; the one that proposes runs
// on the machine's own model server, which has none.
func Priced(ref string) bool {
	_, ok := prices[modelID(ref)]
	return ok
}

// Cost is what u costs on the model ref's list price, in dollars: nothing
// for a model with no price, the machine's own.
func Cost(ref string, u Usage) float64 {
	p, ok := prices[modelID(ref)]
	if !ok {
		return 0
	}
	const m = 1e6
	return (float64(u.Input)*p.in + float64(u.Output)*p.out +
		float64(u.CacheWrite)*2*p.in + float64(u.CacheRead)*p.cacheRead) / m
}
