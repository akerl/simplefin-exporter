// Package fetcher pulls data from SimpleFIN
package fetcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/akerl/simplefin-exporter/config"

	"github.com/akerl/metrics/metrics"
	"github.com/akerl/metrics/server"
	"github.com/akerl/timber/v2/log"
)

const (
	accountsEndpoint = "/accounts"
)

var nonPrintableRegex = regexp.MustCompile(`[[:^print:]]`)

var logger = log.NewLogger("simplefin-exporter.fetcher")

// Fetcher defines the ticker fetching engine
type Fetcher struct {
	Interval  int
	AccessURL string
	Cache     *server.Cache
	Ignore    []string
}

type org struct {
	Domain string `json:"domain"`
}

type account struct {
	Org     org    `json:"org"`
	Name    string `json:"name"`
	ID      string `json:"id"`
	Balance string `json:"balance"`
}

type accounts struct {
	Errors   []string  `json:"errors"`
	Accounts []account `json:"accounts"`
}

// NewFetcher creates a new syslog engine from the given config
func NewFetcher(conf config.Config, cache *server.Cache) *Fetcher {
	return &Fetcher{
		Interval:  conf.Interval,
		AccessURL: conf.AccessURL,
		Ignore:    conf.Ignore,
		Cache:     cache,
	}
}

// RunAsync launches the fetcher engine in the background
func (f *Fetcher) RunAsync() {
	go f.Run()
}

// Run launches the fetcher engine in the foreground
func (f *Fetcher) Run() {
	for {
		logger.DebugMsg("running fetcher loop")
		ms, err := f.fetchAccounts()
		if err != nil {
			panic(err)
		}

		f.Cache.MetricSet = ms
		time.Sleep(time.Duration(f.Interval) * time.Second)
	}
}

//revive:disable-next-line:cognitive-complexity
func (f *Fetcher) fetchAccounts() (metrics.MetricSet, error) {
	url := f.AccessURL + accountsEndpoint

	resp, err := http.Get(url)
	if err != nil {
		return metrics.MetricSet{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return metrics.MetricSet{}, err
	}

	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("api error %d: %s", resp.StatusCode, body)
		return metrics.MetricSet{}, err
	}

	var a accounts
	err = json.Unmarshal(body, &a)
	if err != nil {
		return metrics.MetricSet{}, err
	}
	if len(a.Errors) > 0 {
		err := fmt.Errorf("api returned errors: %v+", a.Errors)
		return metrics.MetricSet{}, err
	}

	ms := metrics.MetricSet{
		metrics.Metric{
			Name:  "last_updated",
			Type:  "gauge",
			Value: fmt.Sprintf("%d", time.Now().Unix()),
		},
	}
	for _, item := range a.Accounts {
		if f.skip(item.ID) {
			continue
		}
		name := nonPrintableRegex.ReplaceAllString(item.Name, "")
		ms = append(ms, metrics.Metric{
			Name: "simplefin_balance",
			Type: "gauge",
			Tags: map[string]string{
				"account": name,
				"domain":  item.Org.Domain,
			},
			Value: item.Balance,
		})
	}
	return ms, nil
}

func (f *Fetcher) skip(id string) bool {
	for _, k := range f.Ignore {
		if k == id {
			return true
		}
	}
	return false
}
