package sevdesk

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// sevDesk's bookkeeping systems: an account on 1.0 books by its own categories (accounting
// types) and tax types and sets; one on 2.0 by DATEV's accounts and tax rules.
const legacyVersion = "1.0"

// Version is the account's bookkeeping system, "1.0" or "2.0", asked once.
func (c *Client) Version() (string, error) {
	if c.version != "" {
		return c.version, nil
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := c.call(http.MethodGet, "/Tools/bookkeepingSystemVersion", nil, nil, "", &v); err != nil {
		return "", err
	}
	c.version = v.Version
	return c.version, nil
}

// Account is the booking account by its number, for a receipt at rate under rule: on 2.0 by
// sevDesk's guidance (see Guide), on 1.0 the category with that number and, for a receipt
// without German VAT but a free one, the rule's tax set — a credit note's one for income.
func (c *Client) Account(number string, rate int, rule string, credit bool) (Account, error) {
	version, err := c.Version()
	if err != nil {
		return Account{}, err
	}
	if version != legacyVersion {
		return c.Guide(number, rate, rule)
	}
	account, err := c.Category(number)
	if err != nil {
		return Account{}, err
	}
	if rule != "" && rule != RuleTaxFree {
		if account.TaxSet, err = c.TaxSet(rule, credit); err != nil {
			return Account{}, err
		}
	}
	return account, nil
}

// Chart is the account's chart of accounts, "skr03" or "skr04", and the id of its accounting
// system, asked once. One sevDesk does not name is taken as SKR04, its default.
func (c *Client) Chart() (chart, system string, err error) {
	if c.chart != "" {
		return c.chart, c.system, nil
	}
	var clients []struct {
		ChartOfAccounts  string `json:"chartOfAccounts"`
		AccountingSystem struct {
			ID json.Number `json:"id"`
		} `json:"accountingSystem"`
	}
	if err := c.call(http.MethodGet, "/SevClient", nil, nil, "", &clients); err != nil {
		return "", "", err
	}
	c.chart, c.system = "skr04", skr04System
	if len(clients) > 0 {
		if strings.EqualFold(clients[0].ChartOfAccounts, "skr03") {
			c.chart, c.system = "skr03", skr03System
		}
		if id := clients[0].AccountingSystem.ID.String(); id != "" {
			c.system = id
		}
	}
	return c.chart, c.system, nil
}

// Category is the category (accounting type) of a 1.0 account with that number in its chart of
// accounts — SKR03 or SKR04, see Chart — or that name. Several may be meant — 6805 is both
// Festnetz and Mobil, and a category sevDesk made on booking without a receipt has the name of
// one with a number but no number — so it is the one booked on most so far. A booking account
// made in sevDesk — Körperschaftsteuer on 7600, say — carries its number not itself but in an
// AccountingSystemNumber of its chart's system: found by that.
func (c *Client) Category(number string) (Account, error) {
	var types []struct {
		ID     json.Number `json:"id"`
		Name   string      `json:"name"`
		Skr03  string      `json:"skr03"`
		Skr04  string      `json:"skr04"`
		Active json.Number `json:"active"`
	}
	chart, system, err := c.Chart()
	if err != nil {
		return Account{}, err
	}
	if err := c.call(http.MethodGet, "/AccountingType", url.Values{"limit": {"5000"}}, nil, "", &types); err != nil {
		return Account{}, err
	}
	number = strings.TrimSpace(number)
	names := map[string]bool{strings.ToLower(number): true}
	own, err := c.ownAccounts(number, system)
	if err != nil {
		return Account{}, err
	}
	numbered := func(skr03, skr04 string) bool {
		if chart == "skr03" {
			return skr03 == number
		}
		return skr04 == number
	}
	for _, t := range types {
		if (numbered(t.Skr03, t.Skr04) || own[t.ID.String()]) && t.Active != "0" {
			names[strings.ToLower(t.Name)] = true
		}
	}
	var best Account
	most := -1
	for _, t := range types {
		if !numbered(t.Skr03, t.Skr04) && !own[t.ID.String()] && !names[strings.ToLower(t.Name)] || t.Active == "0" {
			continue
		}
		var used struct {
			Total json.Number `json:"total"`
		}
		query := url.Values{"accountingType[id]": {t.ID.String()}, "accountingType[objectName]": {"AccountingType"}, "countAll": {"true"}, "limit": {"1"}}
		if err := c.callRaw(http.MethodGet, "/VoucherPos", query, &used); err != nil {
			return Account{}, err
		}
		if n, _ := strconv.Atoi(used.Total.String()); n > most {
			most, best = n, Account{Category: t.ID.String(), Name: t.Name}
		}
	}
	if most < 0 {
		return Account{}, fmt.Errorf("sevDesk: no category with the account or name %s", number)
	}
	return best, nil
}

// sevDesk's accounting systems SKR03 and SKR04, as its AccountingSystemNumbers name them.
const (
	skr03System = "1"
	skr04System = "2"
)

// ownAccounts are the categories, by id, that carry number in the accounting system by an
// AccountingSystemNumber: the booking accounts made in sevDesk, whose number is not in the
// category itself.
func (c *Client) ownAccounts(number, system string) (map[string]bool, error) {
	var nums []struct {
		Number         string `json:"number"`
		AccountingType struct {
			ID json.Number `json:"id"`
		} `json:"accountingType"`
		AccountingSystem struct {
			ID json.Number `json:"id"`
		} `json:"accountingSystem"`
	}
	if err := c.call(http.MethodGet, "/AccountingSystemNumber", url.Values{"number": {number}, "limit": {"100"}}, nil, "", &nums); err != nil {
		return nil, err
	}
	own := map[string]bool{}
	for _, n := range nums {
		if n.Number == number && n.AccountingSystem.ID.String() == system {
			own[n.AccountingType.ID.String()] = true
		}
	}
	return own, nil
}
