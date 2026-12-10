package botapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var ErrConfig = errors.New("gtg: bot api configuration rejected")
var ErrResponse = errors.New("gtg: bot api response rejected")
var ErrLimit = errors.New("gtg: bot api limit exceeded")

type Params map[string]any

type Upload struct {
	Name        string
	ContentType string
	Data        []byte
}

type Result struct {
	Raw json.RawMessage
}

type APIError struct {
	Code        int
	Description string
	RetryAfter  time.Duration
}

func (x *APIError) Error() string {
	if x == nil || x.Description == "" {
		return ErrResponse.Error()
	}
	return ErrResponse.Error() + ": " + x.Description
}

func (x *APIError) Is(target error) bool {
	return target == ErrResponse
}

type Option func(*config) error

type config struct {
	baseURL       *url.URL
	httpClient    *http.Client
	retries       int
	maxRetryAfter time.Duration
	maxResponse   int64
	maxDownload   int64
	maxUpload     int64
}

type Client struct {
	token string
	value config
	mu    sync.Mutex
}

func New(token string, options ...Option) (*Client, error) {
	if token == "" || strings.ContainsAny(token, "/?&# \t\r\n") {
		return nil, ErrConfig
	}
	baseURL, err := url.Parse("https://api.telegram.org")
	if err != nil {
		return nil, ErrConfig
	}
	value := config{baseURL: baseURL, httpClient: http.DefaultClient, retries: 2, maxRetryAfter: 30 * time.Second, maxResponse: 8 << 20, maxDownload: 32 << 20, maxUpload: 32 << 20}
	for _, option := range options {
		if option == nil {
			return nil, ErrConfig
		}
		if err := option(&value); err != nil {
			return nil, err
		}
	}
	if value.baseURL == nil || value.httpClient == nil || value.retries < 0 || value.maxRetryAfter < 0 || value.maxResponse < 1024 || value.maxDownload < 1024 || value.maxUpload < 1024 {
		return nil, ErrConfig
	}
	return &Client{token: token, value: value}, nil
}

func WithBaseURL(raw string) Option {
	return func(value *config) error {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return ErrConfig
		}
		value.baseURL = parsed
		return nil
	}
}

func WithHTTPClient(client *http.Client) Option {
	return func(value *config) error {
		if client == nil {
			return ErrConfig
		}
		value.httpClient = client
		return nil
	}
}

func WithProxy(raw string) Option {
	return func(value *config) error {
		proxy, err := url.Parse(raw)
		if err != nil || proxy.Scheme == "" || proxy.Host == "" {
			return ErrConfig
		}
		transport, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return ErrConfig
		}
		copyTransport := transport.Clone()
		copyTransport.Proxy = http.ProxyURL(proxy)
		value.httpClient = &http.Client{Transport: copyTransport}
		return nil
	}
}

func WithRetry(retries int, maxRetryAfter time.Duration) Option {
	return func(value *config) error {
		if retries < 0 || maxRetryAfter < 0 {
			return ErrConfig
		}
		value.retries = retries
		value.maxRetryAfter = maxRetryAfter
		return nil
	}
}

func WithLimits(response, download, upload int64) Option {
	return func(value *config) error {
		if response < 1024 || download < 1024 || upload < 1024 {
			return ErrConfig
		}
		value.maxResponse = response
		value.maxDownload = download
		value.maxUpload = upload
		return nil
	}
}

func (x *Client) Call(ctx context.Context, method string, params Params) (Result, error) {
	if x == nil || ctx == nil || !validMethod(method) {
		return Result{}, ErrConfig
	}
	requestBody, contentType, err := x.encode(params)
	if err != nil {
		return Result{}, err
	}
	for attempt := 0; ; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, x.methodURL(method), bytes.NewReader(requestBody))
		if err != nil {
			return Result{}, ErrConfig
		}
		request.Header.Set("Content-Type", contentType)
		response, err := x.value.httpClient.Do(request)
		if err != nil {
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			return Result{}, ErrResponse
		}
		result, apiError, decodeErr := x.decodeResponse(response)
		response.Body.Close()
		if decodeErr == nil {
			return result, nil
		}
		if apiError == nil || apiError.RetryAfter <= 0 || apiError.RetryAfter > x.value.maxRetryAfter || attempt >= x.value.retries {
			return Result{}, decodeErr
		}
		if err := sleep(ctx, apiError.RetryAfter); err != nil {
			return Result{}, err
		}
	}
}

func (x *Client) Typed() GeneratedClient {
	return GeneratedClient{Client: x}
}

func (x *Client) GetUpdates(ctx context.Context, offset int64, timeout time.Duration, allowedUpdates []string) ([]Object, error) {
	if timeout < 0 || timeout > 60*time.Second || offset < 0 {
		return nil, ErrConfig
	}
	params := Params{}
	if offset != 0 {
		params["offset"] = offset
	}
	if timeout != 0 {
		params["timeout"] = int64(timeout / time.Second)
	}
	if len(allowedUpdates) != 0 {
		params["allowed_updates"] = allowedUpdates
	}
	result, err := x.Call(ctx, "getUpdates", params)
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(result.Raw, &raw); err != nil {
		return nil, ErrResponse
	}
	if len(raw) > 10000 {
		return nil, ErrLimit
	}
	updates := make([]Object, len(raw))
	for index := range raw {
		if err := json.Unmarshal(raw[index], &updates[index]); err != nil {
			return nil, ErrResponse
		}
	}
	return updates, nil
}

func (x *Client) Download(ctx context.Context, filePath string) ([]byte, error) {
	if x == nil || ctx == nil || !safeFilePath(filePath) {
		return nil, ErrConfig
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, x.fileURL(filePath), nil)
	if err != nil {
		return nil, ErrConfig
	}
	response, err := x.value.httpClient.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrResponse
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, ErrResponse
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, x.value.maxDownload+1))
	if err != nil {
		return nil, ErrResponse
	}
	if int64(len(body)) > x.value.maxDownload {
		clear(body)
		return nil, ErrLimit
	}
	return body, nil
}

func (x *Client) methodURL(method string) string {
	value := *x.value.baseURL
	value.Path = path.Join(value.Path, "bot"+x.token, method)
	return value.String()
}

func (x *Client) fileURL(filePath string) string {
	value := *x.value.baseURL
	value.Path = path.Join(value.Path, "file", "bot"+x.token, filePath)
	return value.String()
}

// transformNestedUploads replaces Upload values nested inside maps and slices
// with attach:// references, collecting the files to send as multipart parts.
func transformNestedUploads(value any, uploads *[]Upload) any {
	switch typed := value.(type) {
	case Upload:
		index := len(*uploads)
		*uploads = append(*uploads, typed)
		return fmt.Sprintf("attach://%d", index)
	case map[string]any:
		converted := make(map[string]any, len(typed))
		for key, item := range typed {
			converted[key] = transformNestedUploads(item, uploads)
		}
		return converted
	case []any:
		converted := make([]any, len(typed))
		for index, item := range typed {
			converted[index] = transformNestedUploads(item, uploads)
		}
		return converted
	default:
		return value
	}
}

// renumberAttaches shifts attach://N references by offset so every nested
// upload keeps a unique multipart part name.
func renumberAttaches(value any, offset int) any {
	switch typed := value.(type) {
	case string:
		var id int
		if n, err := fmt.Sscanf(typed, "attach://%d", &id); err == nil && n == 1 {
			return fmt.Sprintf("attach://%d", id+offset)
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = renumberAttaches(item, offset)
		}
		return typed
	case []any:
		for index, item := range typed {
			typed[index] = renumberAttaches(item, offset)
		}
		return typed
	default:
		return value
	}
}

func (x *Client) encode(params Params) ([]byte, string, error) {
	if len(params) > 128 {
		return nil, "", ErrLimit
	}
	for key := range params {
		if !validParameter(key) {
			return nil, "", ErrConfig
		}
	}
	if body, handled, err := encodeFlatParams(params, x.value.maxUpload); handled {
		return body, "application/json", err
	}
	var nested []Upload
	transformed := make(Params, len(params))
	for key, value := range params {
		if upload, ok := value.(Upload); ok {
			transformed[key] = upload
			continue
		}
		var collected []Upload
		converted := transformNestedUploads(value, &collected)
		if len(collected) > 0 {
			offset := len(nested)
			nested = append(nested, collected...)
			converted = renumberAttaches(converted, offset)
		}
		transformed[key] = converted
	}
	multipartRequired := len(nested) > 0
	for _, value := range params {
		if _, ok := value.(Upload); ok {
			multipartRequired = true
		}
	}
	if !multipartRequired {
		body, err := json.Marshal(params)
		if err != nil {
			return nil, "", ErrConfig
		}
		if int64(len(body)) > x.value.maxUpload {
			clear(body)
			return nil, "", ErrLimit
		}
		return body, "application/json", nil
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	writeFile := func(name, filename, contentType string, data []byte) error {
		if !validUploadName(filename) || int64(len(data)) > x.value.maxUpload || strings.ContainsAny(contentType, "\r\n") {
			return ErrLimit
		}
		head := textproto.MIMEHeader{}
		head.Set("Content-Disposition", "form-data; name=\""+name+"\"; filename=\""+filename+"\"")
		if contentType != "" {
			head.Set("Content-Type", contentType)
		}
		part, err := writer.CreatePart(head)
		if err != nil {
			return err
		}
		_, err = part.Write(data)
		return err
	}
	for key, value := range transformed {
		if upload, ok := value.(Upload); ok {
			if err := writeFile(key, upload.Name, upload.ContentType, upload.Data); err != nil {
				if err == ErrLimit {
					return nil, "", ErrLimit
				}
				return nil, "", ErrResponse
			}
			continue
		}
		text, err := formValue(value)
		if err != nil {
			return nil, "", ErrConfig
		}
		if err := writer.WriteField(key, text); err != nil {
			return nil, "", ErrResponse
		}
	}
	for index, upload := range nested {
		if err := writeFile(strconv.Itoa(index), upload.Name, upload.ContentType, upload.Data); err != nil {
			if err == ErrLimit {
				return nil, "", ErrLimit
			}
			return nil, "", ErrResponse
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", ErrResponse
	}
	if int64(body.Len()) > x.value.maxUpload {
		return nil, "", ErrLimit
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

var apiBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

func putAPIBuffer(buf *bytes.Buffer) {
	clear(buf.Bytes())
	if buf.Cap() <= 64<<10 {
		buf.Reset()
		apiBuffers.Put(buf)
	}
}

// Copy unescaped UTF-8 directly. Delegate escapes and invalid UTF-8 to the
// standard encoder to preserve JSON and HTML escaping exactly.
func writeJSONString(buf *bytes.Buffer, value string) {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= utf8.RuneSelf {
			r, size := utf8.DecodeRuneInString(value[i:])
			if (r != utf8.RuneError || size > 1) && r != '\u2028' && r != '\u2029' {
				i += size - 1
				continue
			}
		}
		if c < 0x20 || c >= utf8.RuneSelf || c == '"' || c == '\\' || c == '&' || c == '<' || c == '>' {
			encoded, _ := json.Marshal(value)
			buf.Write(encoded)
			return
		}
	}
	buf.WriteByte('"')
	buf.WriteString(value)
	buf.WriteByte('"')
}

func encodeFlatParams(params Params, limit int64) ([]byte, bool, error) {
	if params == nil {
		if limit < 4 {
			return nil, true, ErrLimit
		}
		return []byte("null"), true, nil
	}
	var small [16]string
	keys := small[:0]
	for k, value := range params {
		switch value.(type) {
		case nil, string, int, int64, int32, bool:
			keys = append(keys, k)
		default:
			return nil, false, nil
		}
	}
	slices.Sort(keys)
	buf := apiBuffers.Get().(*bytes.Buffer)
	defer putAPIBuffer(buf)
	buf.WriteByte('{')
	for i, k := range keys {
		if i != 0 {
			buf.WriteByte(',')
		}
		// Parameter names have already passed validParameter (ASCII).
		buf.WriteByte('"')
		buf.WriteString(k)
		buf.WriteString("\":")
		switch v := params[k].(type) {
		case string:
			if int64(len(v)) > limit-int64(buf.Len()) {
				return nil, true, ErrLimit
			}
			writeJSONString(buf, v)
		case int:
			buf.Write(strconv.AppendInt(buf.AvailableBuffer(), int64(v), 10))
		case int32:
			buf.Write(strconv.AppendInt(buf.AvailableBuffer(), int64(v), 10))
		case int64:
			buf.Write(strconv.AppendInt(buf.AvailableBuffer(), v, 10))
		case bool:
			buf.Write(strconv.AppendBool(buf.AvailableBuffer(), v))
		case nil:
			buf.WriteString("null")
		}
		if int64(buf.Len()) >= limit {
			return nil, true, ErrLimit
		}
	}
	buf.WriteByte('}')
	if int64(buf.Len()) > limit {
		return nil, true, ErrLimit
	}
	// RoundTripper may consume the body asynchronously after Do returns.
	// Retries and redirects also need the identical immutable bytes.
	return bytes.Clone(buf.Bytes()), true, nil
}

func (x *Client) decodeResponse(response *http.Response) (Result, *APIError, error) {
	if response == nil {
		return Result{}, nil, ErrResponse
	}
	buf := apiBuffers.Get().(*bytes.Buffer)
	defer putAPIBuffer(buf)
	limit := x.value.maxResponse
	if limit < math.MaxInt64 {
		limit++
	}
	if _, err := buf.ReadFrom(io.LimitReader(response.Body, limit)); err != nil {
		return Result{}, nil, ErrResponse
	}
	body := buf.Bytes()
	if int64(len(body)) > x.value.maxResponse {
		return Result{}, nil, ErrLimit
	}
	var envelope struct {
		OK          *bool           `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int64 `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.OK == nil {
		return Result{}, nil, ErrResponse
	}
	if response.StatusCode < 200 || response.StatusCode > 299 || !*envelope.OK {
		apiError := &APIError{Code: envelope.ErrorCode, Description: envelope.Description}
		if envelope.Parameters.RetryAfter > 0 {
			apiError.RetryAfter = time.Duration(envelope.Parameters.RetryAfter) * time.Second
		}
		return Result{}, apiError, apiError
	}
	if len(envelope.Result) == 0 {
		return Result{}, nil, ErrResponse
	}
	return Result{Raw: envelope.Result}, nil, nil
}

func formValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case bool:
		return strconv.FormatBool(typed), nil
	case int:
		return strconv.Itoa(typed), nil
	case int64:
		return strconv.FormatInt(typed, 10), nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case json.Number:
		return typed.String(), nil
	default:
		data, err := json.Marshal(value)
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
}

func validMethod(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, character := range value {
		if character < 'A' || character > 'Z' {
			if character < 'a' || character > 'z' {
				if character < '0' || character > '9' {
					if character != '_' {
						return false
					}
				}
			}
		}
	}
	return true
}

func validParameter(value string) bool {
	return validMethod(value)
}

func safeFilePath(value string) bool {
	return value != "" && !strings.HasPrefix(value, "/") && path.Clean(value) == value && !strings.HasPrefix(value, "../") && !strings.Contains(value, "\\")
}

func validUploadName(value string) bool {
	return value != "" && path.Base(value) == value && !strings.ContainsAny(value, "\\\"\r\n")
}

func sleep(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func secureEqual(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

func (x Result) Object() (Object, error) {
	var result Object
	if err := json.Unmarshal(x.Raw, &result); err != nil {
		return nil, ErrResponse
	}
	return result, nil
}

func (x Result) Bool() (bool, error) {
	var result bool
	if err := json.Unmarshal(x.Raw, &result); err != nil {
		return false, ErrResponse
	}
	return result, nil
}

func (x Result) String() (string, error) {
	var result string
	if err := json.Unmarshal(x.Raw, &result); err != nil {
		return "", ErrResponse
	}
	return result, nil
}

func (x Result) Int64() (int64, error) {
	var result int64
	if err := json.Unmarshal(x.Raw, &result); err != nil {
		return 0, ErrResponse
	}
	return result, nil
}

func (x Result) Decode(value any) error {
	if value == nil || json.Unmarshal(x.Raw, value) != nil {
		return ErrResponse
	}
	return nil
}
