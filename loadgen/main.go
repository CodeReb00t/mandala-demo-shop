// Command loadgen sends simulated customer traffic to the orders service.
//
// Scenarios:
//
//	normal    everyday shoppers: a few items each, some with coupons
//	coupons   a marketing email went out: lots of shoppers typing in coupon codes
//	sale      the weekend sale: shoppers buying discounted sale items
//	rush      a limited sneaker drop: a crowd buys the same item at the same moment
//
// Usage:
//
//	go run ./loadgen -scenario normal -rps 5
//	go run ./loadgen -scenario rush
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"sync"
	"syscall"
	"time"
)

var everyday = []string{
	"TEA-ASSAM-250", "MUG-STEEL", "KURTA-COTTON-M", "NOTEBOOK-A5",
	"HEADPHONES-BT", "SPICE-BOX", "BOTTLE-COPPER", "DIARY-2027",
}

var saleItems = []string{
	"SALE-CHAI-MASALA", "SALE-INCENSE", "SALE-SOAP-NEEM", "SALE-BOOKMARK", "SALE-COASTERS",
}

// Codes shoppers really type, including old and mistyped ones.
var (
	goodCoupons  = []string{"WELCOME10", "FESTIVE20", "welcome10"}
	otherCoupons = []string{"SUMMER15", "WELCOME1O", "FESTIVE-20", "DIWALI50", "NEWYEAR25"}
)

type item struct {
	SKU string `json:"sku"`
	Qty int    `json:"qty"`
}

type orderRequest struct {
	CustomerID string `json:"customer_id"`
	Items      []item `json:"items"`
	Coupon     string `json:"coupon,omitempty"`
	CardToken  string `json:"card_token"`
}

func main() {
	target := flag.String("target", envOr("ORDERS_URL", "http://localhost:8081"), "orders service base URL")
	scenario := flag.String("scenario", "normal", "normal, coupons, sale or rush")
	rps := flag.Float64("rps", 5, "orders per second (not used by rush)")
	duration := flag.Duration("duration", 0, "how long to run; 0 means until stopped (rush runs once)")
	crowd := flag.Int("crowd", 100, "rush: number of shoppers buying at the same moment")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}

	g := &generator{target: *target, client: &http.Client{Timeout: 10 * time.Second}, counts: map[string]int{}}

	switch *scenario {
	case "normal":
		g.steady(ctx, *rps, normalOrder)
	case "coupons":
		g.steady(ctx, *rps, couponOrder)
	case "sale":
		g.steady(ctx, *rps, saleOrder)
	case "rush":
		g.rush(ctx, *crowd)
	default:
		log.Fatalf("unknown scenario %q", *scenario)
	}
	g.report()
}

type generator struct {
	target string
	client *http.Client

	mu     sync.Mutex
	counts map[string]int
}

// steady sends orders built by next at a fixed rate until ctx is done.
func (g *generator) steady(ctx context.Context, rps float64, next func() orderRequest) {
	log.Printf("sending %.1f orders/s to %s (Ctrl+C to stop)", rps, g.target)
	tick := time.NewTicker(time.Duration(float64(time.Second) / rps))
	defer tick.Stop()
	report := time.NewTicker(10 * time.Second)
	defer report.Stop()

	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-report.C:
			g.report()
		case <-tick.C:
			wg.Add(1)
			go func() {
				defer wg.Done()
				g.send(ctx, next())
			}()
		}
	}
}

// rush sends crowd orders for the limited item at the same instant.
func (g *generator) rush(ctx context.Context, crowd int) {
	log.Printf("%d shoppers buying LTD-SNEAKER-DROP at once", crowd)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range crowd {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			g.send(ctx, orderRequest{
				CustomerID: customer(),
				Items:      []item{{SKU: "LTD-SNEAKER-DROP", Qty: 1}},
				CardToken:  "tok_visa",
			})
		}()
	}
	close(start)
	wg.Wait()
}

func (g *generator) send(ctx context.Context, o orderRequest) {
	body, _ := json.Marshal(o)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.target+"/orders", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")

	result := "network_error"
	resp, err := g.client.Do(req)
	if err == nil {
		var eb struct {
			Error string `json:"error"`
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		_ = json.Unmarshal(b, &eb)
		result = fmt.Sprintf("%d %s", resp.StatusCode, eb.Error)
	} else if ctx.Err() != nil {
		return
	}

	g.mu.Lock()
	g.counts[result]++
	g.mu.Unlock()
}

func (g *generator) report() {
	g.mu.Lock()
	defer g.mu.Unlock()
	keys := make([]string, 0, len(g.counts))
	for k := range g.counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		log.Printf("  %-32s %d", k, g.counts[k])
	}
	log.Println("  ---")
}

func normalOrder() orderRequest {
	o := orderRequest{CustomerID: customer(), Items: basket(everyday, 1+rand.IntN(3)), CardToken: card()}
	switch r := rand.Float64(); {
	case r < 0.12:
		o.Coupon = pick(goodCoupons)
	case r < 0.14:
		o.Coupon = "SUMMER15"
	}
	return o
}

func couponOrder() orderRequest {
	o := normalOrder()
	if rand.Float64() < 0.5 {
		o.Coupon = pick(goodCoupons)
	} else {
		o.Coupon = pick(otherCoupons)
	}
	return o
}

func saleOrder() orderRequest {
	if rand.Float64() < 0.3 {
		return normalOrder()
	}
	return orderRequest{CustomerID: customer(), Items: []item{{SKU: pick(saleItems), Qty: 1}}, CardToken: card()}
}

// basket returns n different products from skus, each with qty 1 or 2.
func basket(skus []string, n int) []item {
	perm := rand.Perm(len(skus))
	items := make([]item, 0, n)
	for _, i := range perm[:n] {
		items = append(items, item{SKU: skus[i], Qty: 1 + rand.IntN(2)})
	}
	return items
}

// card returns a test card token; about 1 in 100 is declined.
func card() string {
	if rand.Float64() < 0.01 {
		return "tok_declined"
	}
	return pick([]string{"tok_visa", "tok_mastercard", "tok_rupay"})
}

func customer() string { return fmt.Sprintf("cust_%04d", rand.IntN(5000)) }

func pick(xs []string) string { return xs[rand.IntN(len(xs))] }

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
