// Package jmap은 Stalwart의 JMAP(RFC 8620, RFC 8621)으로 메일을 읽는다.
//
// 설정한 서버에만 연결한다. 본문의 그림과 링크는 물론이고, 서버가 알려 준 주소도 호스트를 설정한 값으로 바꿔서 쓴다.
// 오류에는 상태 코드만 넣고 주소, 계정, 응답의 내용을 넣지 않는다.
package jmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	capabilityCore = "urn:ietf:params:jmap:core"
	capabilityMail = "urn:ietf:params:jmap:mail"
	wellKnown      = "/.well-known/jmap"

	// polledKeyword는 목록을 확인한 메일에 붙인다. 거절한 메일을 1분마다 다시 읽고 세지 않게 한다.
	polledKeyword = "journey-polled"

	// :all이 없으면 마지막 머리글만 오는데, 그것은 보낸 사람이 넣은 값일 수 있다(RFC 8621 4.1.3).
	authText = "header:Authentication-Results:asText:all"
	authRaw  = "header:Authentication-Results:asRaw:all"
	fromAll  = "header:From:asAddresses:all"

	requestTimeout = 15 * time.Second
	maxResponse    = 16 << 20
	maxBodyValue   = 1 << 20
)

// Client는 app.Mailbox를 구현한다.
type Client struct {
	base               *url.URL
	username, password string
	http               *http.Client
}

var _ app.Mailbox = (*Client)(nil)

// New는 설정한 서버만 부르는 클라이언트이다. transport가 nil이면 프록시를 쓰지 않는 기본 연결이다.
func New(cfg app.Config, transport http.RoundTripper) (*Client, error) {
	base, err := url.Parse(cfg.SessionURL)
	if err != nil || base.Host == "" || base.Scheme != "http" && base.Scheme != "https" || base.User != nil || cfg.Username == "" || cfg.Password == "" {
		return nil, errors.New("JMAP 설정이 올바르지 않습니다")
	}
	if transport == nil {
		direct := http.DefaultTransport.(*http.Transport).Clone()
		direct.Proxy = nil
		transport = direct
	}
	return &Client{base: base, username: cfg.Username, password: cfg.Password, http: &http.Client{
		Transport: onlyHost{scheme: base.Scheme, host: base.Host, next: transport}, Timeout: requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// onlyHost는 설정한 서버가 아닌 곳으로 나가는 요청을 막는다.
type onlyHost struct {
	scheme, host string
	next         http.RoundTripper
}

func (t onlyHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != t.scheme || r.URL.Host != t.host {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, errors.New("허용하지 않은 호스트")
	}
	return t.next.RoundTrip(r)
}

func failed(reason string) error {
	return fmt.Errorf("%w: JMAP %s", domain.ErrProviderUnavailable, reason)
}

// local은 서버가 알려 준 주소의 경로만 쓰고 scheme과 호스트를 설정한 값으로 바꾼다.
// Stalwart는 공개 주소를 알려 주는데, 파드에서는 클러스터 안의 서비스로만 연결할 수 있다.
func (c *Client) local(raw string) (*url.URL, error) {
	target, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(target.Path, "/") {
		return nil, failed("주소 형식")
	}
	target.Scheme, target.Host, target.User, target.Fragment = c.base.Scheme, c.base.Host, nil, ""
	return target, nil
}

func (c *Client) do(ctx context.Context, method string, target *url.URL, body []byte, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, failed("요청")
	}
	request.SetBasicAuth(c.username, c.password)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, failed("연결") // err에는 주소가 들어 있다
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: JMAP 404", domain.ErrNotFound)
	}
	if response.StatusCode != http.StatusOK {
		return nil, failed(fmt.Sprintf("상태 %d", response.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, failed("응답")
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: JMAP 응답 크기", domain.ErrValidation)
	}
	return data, nil
}

type session struct {
	APIURL      string            `json:"apiUrl"`
	DownloadURL string            `json:"downloadUrl"`
	Accounts    map[string]string `json:"primaryAccounts"`

	api     *url.URL
	account string
}

func (c *Client) session(ctx context.Context) (session, error) {
	var found session
	target := *c.base
	if target.Path == "" || target.Path == "/" {
		target.Path = wellKnown
	}
	data, err := c.do(ctx, http.MethodGet, &target, nil, maxResponse)
	if errors.Is(err, domain.ErrNotFound) {
		return found, failed("세션 없음") // 메일이 없는 경우와 구분한다
	}
	if err != nil {
		return found, err
	}
	if json.Unmarshal(data, &found) != nil || found.Accounts[capabilityMail] == "" {
		return found, failed("세션 형식")
	}
	found.account = found.Accounts[capabilityMail]
	found.api, err = c.local(found.APIURL)
	return found, err
}

type object map[string]any

// call은 [이름, 인자] 한 쌍이다. 호출의 번호는 순서대로 0, 1, 2이다.
type call struct {
	name string
	args object
}

func (c *Client) run(ctx context.Context, s session, calls ...call) ([]json.RawMessage, error) {
	methods := make([]any, len(calls))
	for i, call := range calls {
		call.args["accountId"] = s.account
		methods[i] = []any{call.name, call.args, fmt.Sprint(i)}
	}
	body, err := json.Marshal(object{"using": []string{capabilityCore, capabilityMail}, "methodCalls": methods})
	if err != nil {
		return nil, err
	}
	data, err := c.do(ctx, http.MethodPost, s.api, body, maxResponse)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, failed("API 없음")
	}
	if err != nil {
		return nil, err
	}
	var reply struct {
		MethodResponses [][]json.RawMessage `json:"methodResponses"`
	}
	if json.Unmarshal(data, &reply) != nil || len(reply.MethodResponses) != len(calls) {
		return nil, failed("응답 형식")
	}
	results := make([]json.RawMessage, len(calls))
	for i, response := range reply.MethodResponses {
		var name string
		if len(response) != 3 || json.Unmarshal(response[0], &name) != nil || name != calls[i].name {
			return nil, failed(calls[i].name + " 오류")
		}
		results[i] = response[1]
	}
	return results, nil
}

type address struct {
	Email string `json:"email"`
}

// Pending은 받은편지함에서 아직 확인하지 않은 메일을 오래된 것부터 읽는다. 본문은 읽지 않는다.
func (c *Client) Pending(ctx context.Context, limit int) ([]app.Envelope, error) {
	s, err := c.session(ctx)
	if err != nil {
		return nil, err
	}
	results, err := c.run(ctx, s, call{"Mailbox/query", object{"filter": object{"role": "inbox"}}})
	if err != nil {
		return nil, err
	}
	var inbox struct {
		IDs []string `json:"ids"`
	}
	if json.Unmarshal(results[0], &inbox) != nil || len(inbox.IDs) == 0 {
		return nil, failed("받은편지함 없음")
	}
	results, err = c.run(ctx, s,
		call{"Email/query", object{"filter": object{"inMailbox": inbox.IDs[0], "notKeyword": polledKeyword},
			"sort": []object{{"property": "receivedAt", "isAscending": true}}, "limit": limit}},
		call{"Email/get", object{"#ids": object{"resultOf": "0", "name": "Email/query", "path": "/ids"},
			"properties": []string{"id", "messageId", "receivedAt", fromAll, authText, authRaw}}})
	if err != nil {
		return nil, err
	}
	var found struct {
		List []struct {
			ID         string      `json:"id"`
			MessageID  []string    `json:"messageId"`
			ReceivedAt time.Time   `json:"receivedAt"`
			From       [][]address `json:"header:From:asAddresses:all"`
			AuthText   []string    `json:"header:Authentication-Results:asText:all"`
			AuthRaw    []string    `json:"header:Authentication-Results:asRaw:all"`
		} `json:"list"`
	}
	if json.Unmarshal(results[1], &found) != nil {
		return nil, failed("목록 형식")
	}
	envelopes := make([]app.Envelope, 0, len(found.List))
	for _, mail := range found.List {
		envelope := app.Envelope{ID: mail.ID, ReceivedAt: mail.ReceivedAt}
		if len(mail.MessageID) > 0 {
			envelope.MessageID = mail.MessageID[0]
		}
		for _, header := range mail.From {
			for _, sender := range header {
				envelope.From = append(envelope.From, sender.Email)
			}
		}
		// asText는 =?utf-8?q?...?= 를 풀어 주므로, 서버가 따옴표로 감싼 값에서 새 항목이 만들어질 수 있다. 그런 머리글은 쓰지 않는다.
		if len(mail.AuthText) > 0 && len(mail.AuthRaw) == len(mail.AuthText) && !strings.Contains(mail.AuthRaw[0], "=?") {
			envelope.AuthResults = mail.AuthText[0]
		}
		envelopes = append(envelopes, envelope)
	}
	return envelopes, nil
}

// MarkPolled는 확인한 메일에 표시를 붙인다. 그사이에 지운 메일은 건너뛴다.
func (c *Client) MarkPolled(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	s, err := c.session(ctx)
	if err != nil {
		return err
	}
	update := object{}
	for _, id := range ids {
		update[id] = object{"keywords/" + polledKeyword: true}
	}
	results, err := c.run(ctx, s, call{"Email/set", object{"update": update}})
	if err != nil {
		return err
	}
	var result struct {
		NotUpdated map[string]struct {
			Type string `json:"type"`
		} `json:"notUpdated"`
	}
	if json.Unmarshal(results[0], &result) != nil {
		return failed("표시 형식")
	}
	for _, reason := range result.NotUpdated {
		if reason.Type != "notFound" {
			return failed("표시 실패")
		}
	}
	return nil
}

type bodyPart struct {
	PartID string `json:"partId"`
	BlobID string `json:"blobId"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
}

// Fetch는 메일 한 통의 제목과 본문을 읽는다. 첨부는 목록만 읽는다.
func (c *Client) Fetch(ctx context.Context, id string) (app.Content, error) {
	var content app.Content
	s, err := c.session(ctx)
	if err != nil {
		return content, err
	}
	results, err := c.run(ctx, s, call{"Email/get", object{"ids": []string{id},
		"properties":     []string{"subject", "textBody", "htmlBody", "attachments", "bodyValues"},
		"bodyProperties": []string{"partId", "blobId", "type", "name", "size"}, "fetchTextBodyValues": true, "fetchHTMLBodyValues": true,
		"maxBodyValueBytes": maxBodyValue}})
	if err != nil {
		return content, err
	}
	var found struct {
		List []struct {
			Subject     string     `json:"subject"`
			TextBody    []bodyPart `json:"textBody"`
			HTMLBody    []bodyPart `json:"htmlBody"`
			Attachments []bodyPart `json:"attachments"`
			Values      map[string]struct {
				Value string `json:"value"`
			} `json:"bodyValues"`
		} `json:"list"`
	}
	if json.Unmarshal(results[0], &found) != nil {
		return content, failed("메일 형식")
	}
	if len(found.List) == 0 {
		return content, fmt.Errorf("%w: 메일", domain.ErrNotFound)
	}
	mail := found.List[0]
	join := func(parts []bodyPart, kind string) string {
		var text []string
		for _, part := range parts {
			if strings.EqualFold(part.Type, kind) {
				text = append(text, mail.Values[part.PartID].Value)
			}
		}
		return strings.Join(text, "\n")
	}
	content = app.NewContent(mail.Subject, join(mail.HTMLBody, "text/html"), join(mail.TextBody, "text/plain"))
	for _, part := range mail.Attachments {
		content.Attachments = append(content.Attachments, app.Attachment{BlobID: part.BlobID, MIMEType: strings.ToLower(part.Type),
			PDFName: strings.HasSuffix(strings.ToLower(part.Name), ".pdf"), Size: part.Size})
	}
	return content, nil
}

// Download는 첨부 파일을 읽는다. 파일 이름은 주소와 기록에 남으므로 보내지 않는다.
func (c *Client) Download(ctx context.Context, attachment app.Attachment, limit int64) ([]byte, error) {
	s, err := c.session(ctx)
	if err != nil {
		return nil, err
	}
	target, err := c.local(strings.NewReplacer("{accountId}", url.PathEscape(s.account), "{blobId}", url.PathEscape(attachment.BlobID),
		"{name}", "attachment", "{type}", url.QueryEscape("application/octet-stream")).Replace(s.DownloadURL))
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodGet, target, nil, limit)
}
