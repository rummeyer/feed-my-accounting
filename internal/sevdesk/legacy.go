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
// without German VAT but a free one, the rule's tax set.
func (c *Client) Account(number string, rate int, rule string) (Account, error) {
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
		if account.TaxSet, err = c.TaxSet(rule); err != nil {
			return Account{}, err
		}
	}
	return account, nil
}

// skr04Names are SKR04 accounts sevDesk 1.0 keeps a category for by its name only, no number:
// the taxes and duties of the recurring bookings' usual rules. Their number finds them by it.
var skr04Names = map[string]string{
	"7600": "Körperschaftsteuer",
	"7630": "Kapitalertragsteuer 25 %",
	"3759": "Voraussichtliche Beitragsschuld gegenüber den Sozialversicherungsträgern",
}

// Category is the category (accounting type) of a 1.0 account with that SKR04 number, or that
// name. Several may be meant — 6805 is both Festnetz and Mobil, and a category sevDesk made on
// booking without a receipt has the name of one with a number but no number — so it is the one
// booked on most so far. A number no category carries is looked for by its name in skr04Names.
func (c *Client) Category(number string) (Account, error) {
	var types []struct {
		ID     json.Number `json:"id"`
		Name   string      `json:"name"`
		Skr04  string      `json:"skr04"`
		Active json.Number `json:"active"`
	}
	if err := c.call(http.MethodGet, "/AccountingType", url.Values{"limit": {"5000"}}, nil, "", &types); err != nil {
		return Account{}, err
	}
	number = strings.TrimSpace(number)
	names := map[string]bool{strings.ToLower(number): true}
	numbered := false
	for _, t := range types {
		if t.Skr04 == number && t.Active != "0" {
			names[strings.ToLower(t.Name)] = true
			numbered = true
		}
	}
	if name, ok := skr04Names[number]; ok && !numbered {
		names[strings.ToLower(name)] = true
	}
	var best Account
	most := -1
	for _, t := range types {
		if t.Skr04 != number && !names[strings.ToLower(t.Name)] || t.Active == "0" {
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
