package chat

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	Prefix = "/chat"

	photoLimit     = 16 << 20
	fileLimit      = 50 << 20
	fileTimeout    = 3 * time.Minute
	fileKeyLength  = 32
	captionLimit   = 500
	partsMost      = 16
	uploadKept     = 15 * time.Minute
	textLimit      = 8000
	photosAtOnce   = 8
	answerTimeout  = 30 * time.Second
	heartbeatEvery = 20 * time.Second
	defaultPage    = "40"
)

type Server struct {
	Core    string
	ChatID  int64
	Token   string
	Web     fs.FS
	Send    func(contracts.TgUpdate) error
	Hub     *Hub
	Log     *zap.Logger
	HTTP    *http.Client
	Origins []string

	mu      sync.Mutex
	uploads map[string]*upload
}

type upload struct {
	parts   [][]byte
	size    int
	started time.Time
}

func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery(), s.cors)
	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	for _, root := range []string{"", Prefix} {
		api := r.Group(root+"/api", s.authorized)
		api.GET("/threads", s.pass(http.MethodGet, "/threads/{chat}"))
		api.GET("/usage", s.pass(http.MethodGet, "/usage/{chat}"))
		api.GET("/threads/:thread", s.thread)
		api.GET("/events", s.events)
		api.POST("/messages", s.send)
		api.POST("/buttons", s.press)
		api.POST("/attachments", s.upload)
		api.POST("/files", s.uploadFile)
		api.GET("/attachments/:id", s.attachment)
		api.GET("/runs/:id", s.pass(http.MethodGet, "/runs/{chat}/{id}"))
		api.POST("/forms", s.openForm)
		api.GET("/forms/:id", s.pass(http.MethodGet, "/forms/{chat}/{id}"))
		api.POST("/forms/:id/press", s.pass(http.MethodPost, "/forms/{chat}/{id}/press?channel="+contracts.ChannelApp))
		r.GET(root+"/files/:id/:name", s.download)
	}
	r.NoRoute(s.page)
	return r
}

var (
	fileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	uploadID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

	resumeAsked    = []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"}
	resumeAnswered = []string{"Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified", "Cache-Control"}
)

func (s *Server) gather(id, name string, part, parts int, raw []byte) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, u := range s.uploads {
		if now.Sub(u.started) > uploadKept {
			delete(s.uploads, key)
		}
	}
	if s.uploads == nil {
		s.uploads = map[string]*upload{}
	}
	key := id + "/" + name
	u := s.uploads[key]
	if u == nil {
		u = &upload{parts: make([][]byte, parts), started: now}
		s.uploads[key] = u
	}
	if len(u.parts) != parts {
		return nil, false, errors.New("число частей не совпадает с первой частью")
	}
	if u.parts[part] == nil {
		u.size += len(raw)
	}
	u.parts[part] = raw
	if u.size > fileLimit {
		delete(s.uploads, key)
		return nil, false, errors.New("файл больше 50 МБ")
	}
	for _, p := range u.parts {
		if p == nil {
			return nil, false, nil
		}
	}
	delete(s.uploads, key)
	return bytes.Join(u.parts, nil), true, nil
}

func partOf(c *gin.Context) (part, parts int, ok bool) {
	if c.Query("parts") == "" {
		return 0, 1, true
	}
	part, errPart := strconv.Atoi(c.Query("part"))
	parts, errParts := strconv.Atoi(c.Query("parts"))
	if errPart != nil || errParts != nil || parts < 1 || parts > partsMost || part < 0 || part >= parts || !uploadID.MatchString(c.Query("upload")) {
		return 0, 0, false
	}
	return part, parts, true
}

var fileTypes = map[string]string{
	".apk": "application/vnd.android.package-archive",
	".exe": "application/vnd.microsoft.portable-executable",
	".zip": "application/zip",
}

func fileMime(name string) string {
	if mime, ok := fileTypes[strings.ToLower(path.Ext(name))]; ok {
		return mime
	}
	return "application/octet-stream"
}

func (s *Server) fileKey(id, name string) string {
	mac := hmac.New(sha256.New, []byte("file:"+s.Token))
	mac.Write([]byte(id + "/" + name))
	return hex.EncodeToString(mac.Sum(nil))[:fileKeyLength]
}

func publicBase(c *gin.Context) string {
	if given, err := url.Parse(c.Query("base")); err == nil && (given.Scheme == "https" || given.Scheme == "http") && given.Host != "" && given.RawQuery == "" {
		return strings.TrimRight(given.String(), "/")
	}
	scheme := c.GetHeader("X-Forwarded-Proto")
	if scheme == "" {
		scheme = "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
	}
	base := scheme + "://" + c.Request.Host
	if strings.HasPrefix(c.Request.URL.Path, Prefix+"/") {
		base += Prefix
	}
	return base
}

func (s *Server) uploadFile(c *gin.Context) {
	name, caption := c.Query("name"), strings.TrimSpace(c.Query("caption"))
	if !fileName.MatchString(name) {
		fail(c, http.StatusBadRequest, "имя файла: латиница, цифры, точка, дефис, подчёркивание")
		return
	}
	if caption == "" || len([]rune(caption)) > captionLimit {
		fail(c, http.StatusBadRequest, "нужна подпись до 500 знаков")
		return
	}
	part, parts, ok := partOf(c)
	if !ok {
		fail(c, http.StatusBadRequest, "часть файла: part от 0, parts до 16 и upload из 8–64 знаков")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, fileLimit))
	if err != nil {
		fail(c, http.StatusRequestEntityTooLarge, "файл больше 50 МБ")
		return
	}
	if len(raw) == 0 {
		fail(c, http.StatusBadRequest, "пустой файл")
		return
	}
	if parts > 1 {
		whole, done, err := s.gather(c.Query("upload"), name, part, parts, raw)
		if err != nil {
			fail(c, http.StatusBadRequest, err.Error())
			return
		}
		if !done {
			c.JSON(http.StatusAccepted, gin.H{"part": part, "parts": parts})
			return
		}
		raw = whole
	}
	ctx, done := context.WithTimeout(c.Request.Context(), fileTimeout)
	defer done()
	resp, err := s.ask(ctx, http.MethodPost, s.address(c, "/attachments/{chat}"), fileMime(name), bytes.NewReader(raw))
	if err != nil {
		s.unavailable(c, err)
		return
	}
	if resp.StatusCode != http.StatusCreated {
		relay(c, resp)
		return
	}
	var saved struct {
		ID string `json:"id"`
	}
	err = json.NewDecoder(resp.Body).Decode(&saved)
	resp.Body.Close()
	if err != nil || saved.ID == "" {
		fail(c, http.StatusBadGateway, "бот не сохранил файл")
		return
	}
	link := publicBase(c) + "/files/" + url.PathEscape(saved.ID) + "/" + name + "?key=" + s.fileKey(saved.ID, name)
	body, err := json.Marshal(models.OutgoingMessage{Text: caption + "\n" + link, Origin: models.OriginBackground})
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	posted, err := s.ask(ctx, http.MethodPost, s.address(c, "/messages/{chat}"), gin.MIMEJSON, bytes.NewReader(body))
	if err != nil {
		s.unavailable(c, err)
		return
	}
	posted.Body.Close()
	if posted.StatusCode != http.StatusCreated {
		fail(c, http.StatusBadGateway, "файл сохранён, но сообщение о нём не отправилось")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": saved.ID, "link": link})
}

func (s *Server) download(c *gin.Context) {
	id, name := c.Param("id"), c.Param("name")
	given := c.Query("key")
	if s.Token == "" || !fileName.MatchString(name) || len(given) != fileKeyLength || !hmac.Equal([]byte(given), []byte(s.fileKey(id, name))) {
		fail(c, http.StatusNotFound, "такого файла нет")
		return
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, s.Core+"/internal/v1/attachments/"+url.PathEscape(id), nil)
	if err != nil {
		fail(c, http.StatusNotFound, "такого файла нет")
		return
	}
	for _, header := range resumeAsked {
		if v := c.GetHeader(header); v != "" {
			req.Header.Set(header, v)
		}
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		s.unavailable(c, err)
		return
	}
	defer resp.Body.Close()
	h := c.Writer.Header()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
		h.Set("Content-Type", fileMime(name))
		h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	case http.StatusNotModified, http.StatusRequestedRangeNotSatisfiable:
	case http.StatusNotFound:
		fail(c, http.StatusNotFound, "такого файла нет")
		return
	default:
		fail(c, http.StatusBadGateway, "бот сейчас не отвечает")
		return
	}
	for _, header := range resumeAnswered {
		if v := resp.Header.Get(header); v != "" {
			h.Set(header, v)
		}
	}
	c.Status(resp.StatusCode)
	if _, err := io.Copy(c.Writer, resp.Body); err != nil {
		s.Log.Warn("файл отдан не до конца", zap.String("file", name), zap.Error(err))
	}
}

func (s *Server) cors(c *gin.Context) {
	origin := c.GetHeader("Origin")
	for _, allowed := range s.Origins {
		if origin == allowed {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Vary", "Origin")
		}
	}
	if c.Request.Method == http.MethodOptions {
		c.AbortWithStatus(http.StatusNoContent)
	}
}

func (s *Server) authorized(c *gin.Context) {
	given := strings.TrimPrefix(strings.TrimSpace(c.GetHeader("Authorization")), "Bearer ")
	if given == "" {
		given = c.Query("token")
	}
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(given), []byte(s.Token)) != 1 {
		fail(c, http.StatusUnauthorized, "нужен ключ доступа")
	}
}

func fail(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"message": message}})
}

func (s *Server) address(c *gin.Context, path string) string {
	return s.Core + "/internal/v1" + strings.NewReplacer(
		"{chat}", fmt.Sprint(s.ChatID), "{id}", url.PathEscape(c.Param("id")),
	).Replace(path)
}

func (s *Server) ask(ctx context.Context, method, address, mime string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, err
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	return s.HTTP.Do(req)
}

func (s *Server) unavailable(c *gin.Context, err error) {
	if !errors.Is(err, context.Canceled) {
		s.Log.Warn("бот не ответил чату", zap.Error(err))
	}
	fail(c, http.StatusBadGateway, "бот сейчас не отвечает")
}

func relay(c *gin.Context, resp *http.Response) {
	defer resp.Body.Close()
	for _, name := range []string{"Content-Type", "Cache-Control"} {
		if v := resp.Header.Get(name); v != "" {
			c.Header(name, v)
		}
	}
	c.Status(resp.StatusCode)
	_, _ = io.Copy(c.Writer, resp.Body)
}

func (s *Server) pass(method, path string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, done := context.WithTimeout(c.Request.Context(), answerTimeout)
		defer done()
		resp, err := s.ask(ctx, method, s.address(c, path), c.ContentType(), c.Request.Body)
		if err != nil {
			s.unavailable(c, err)
			return
		}
		relay(c, resp)
	}
}

type page struct {
	Runs     json.RawMessage `json:"runs"`
	Messages json.RawMessage `json:"messages"`
	More     bool            `json:"more"`
}

func (p page) full(limit int) bool {
	for _, raw := range []json.RawMessage{p.Runs, p.Messages} {
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) == nil && len(items) >= limit {
			return true
		}
	}
	return false
}

func (s *Server) attachment(c *gin.Context) {
	path := "/attachments/{id}"
	if size := c.Query("size"); size != "" {
		path += "?size=" + url.QueryEscape(size)
	}
	s.pass(http.MethodGet, path)(c)
}

func (s *Server) part(ctx context.Context, address string, into *page) error {
	resp, err := s.ask(ctx, http.MethodGet, address, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", address, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

func (s *Server) thread(c *gin.Context) {
	thread := c.Param("thread")
	if !models.KnownThread(thread) {
		fail(c, http.StatusNotFound, "такого чата нет")
		return
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", defaultPage))
	if err != nil || limit < 1 {
		limit = 40
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if before := c.Query("before"); before != "" {
		q.Set("before", before)
	}
	ctx, done := context.WithTimeout(c.Request.Context(), answerTimeout)
	defer done()
	out := page{Messages: json.RawMessage("[]")}
	newsOnly := thread == models.ThreadDialog && c.Query("from") != ""
	if newsOnly {
		q.Set("from", c.Query("from"))
		out.Runs = json.RawMessage("[]")
	}
	if thread == models.ThreadDialog {
		if err := s.part(ctx, s.address(c, "/messages/{chat}?"+q.Encode()), &out); err != nil {
			s.unavailable(c, err)
			return
		}
	}
	if !newsOnly {
		q.Set("thread", thread)
		if err := s.part(ctx, s.address(c, "/runs/{chat}?"+q.Encode()), &out); err != nil {
			s.unavailable(c, err)
			return
		}
	}
	out.More = out.full(limit)
	c.JSON(http.StatusOK, out)
}

func (s *Server) send(c *gin.Context) {
	var in struct {
		Text        string      `json:"text"`
		Attachments []uuid.UUID `json:"attachments"`
		ReplyTo     *uuid.UUID  `json:"reply_to"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	switch {
	case in.Text == "" && len(in.Attachments) == 0:
		fail(c, http.StatusBadRequest, "пустое сообщение")
		return
	case len([]rune(in.Text)) > textLimit || len(in.Attachments) > photosAtOnce:
		fail(c, http.StatusRequestEntityTooLarge, "слишком большое сообщение")
		return
	}
	now := time.Now().UTC()
	upd := contracts.TgUpdate{UpdateID: now.UnixNano(), ChatID: s.ChatID, Text: in.Text, Channel: contracts.ChannelApp, Date: now}
	for _, id := range in.Attachments {
		upd.Attachments = append(upd.Attachments, id.String())
	}
	if in.ReplyTo != nil {
		upd.ReplyTo = in.ReplyTo.String()
	}
	if err := s.Send(upd); err != nil {
		s.Log.Warn("сообщение из чата не передано", zap.Error(err))
		fail(c, http.StatusBadGateway, "сообщение не передано, попробуй ещё раз")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"sent_at": now})
}

func (s *Server) press(c *gin.Context) {
	var in struct {
		Data string `json:"data"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if _, _, ok := logic.ParseQuestionCallback(in.Data); !ok {
		fail(c, http.StatusBadRequest, "такой кнопки нет")
		return
	}
	now := time.Now().UTC()
	if err := s.Send(contracts.TgUpdate{UpdateID: now.UnixNano(), ChatID: s.ChatID, CallbackData: in.Data, Channel: contracts.ChannelApp, Date: now}); err != nil {
		s.Log.Warn("нажатие кнопки из чата не передано", zap.Error(err))
		fail(c, http.StatusBadGateway, "нажатие не передано, попробуй ещё раз")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"pressed_at": now})
}

var askedForms = map[string]models.FormOpening{
	forms.KindMeal:    {Kind: forms.KindMeal, Meal: &models.MealReport{}},
	forms.KindWorkout: {Kind: forms.KindWorkout, Workout: &models.WorkoutReport{Ask: true}},
}

func (s *Server) openForm(c *gin.Context) {
	var in struct {
		Kind string `json:"kind"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	opening, known := askedForms[in.Kind]
	if !known {
		fail(c, http.StatusBadRequest, "такой формы нет")
		return
	}
	body, err := json.Marshal(opening)
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ctx, done := context.WithTimeout(c.Request.Context(), answerTimeout)
	defer done()
	resp, err := s.ask(ctx, http.MethodPost, s.address(c, "/forms/{chat}?channel="+contracts.ChannelApp), gin.MIMEJSON, bytes.NewReader(body))
	if err != nil {
		s.unavailable(c, err)
		return
	}
	relay(c, resp)
}

func (s *Server) upload(c *gin.Context) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, photoLimit))
	if err != nil {
		fail(c, http.StatusRequestEntityTooLarge, "фото больше 16 МБ")
		return
	}
	mime := http.DetectContentType(raw)
	if !strings.HasPrefix(mime, "image/") {
		fail(c, http.StatusUnsupportedMediaType, "это не изображение")
		return
	}
	ctx, done := context.WithTimeout(c.Request.Context(), answerTimeout)
	defer done()
	resp, err := s.ask(ctx, http.MethodPost, s.address(c, "/attachments/{chat}"), mime, bytes.NewReader(raw))
	if err != nil {
		s.unavailable(c, err)
		return
	}
	relay(c, resp)
}

func (s *Server) events(c *gin.Context) {
	events, leave := s.Hub.Join()
	defer leave()
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	beat := time.NewTicker(heartbeatEvery)
	defer beat.Stop()
	write := func(line string) bool {
		if _, err := io.WriteString(c.Writer, line); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}
	if !write("event: ready\ndata: {}\n\n") {
		return
	}
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-beat.C:
			if !write(": beat\n\n") {
				return
			}
		case event, ok := <-events:
			if !ok || !write("data: "+string(event)+"\n\n") {
				return
			}
		}
	}
}

func (s *Server) page(c *gin.Context) {
	if s.Web == nil || c.Request.Method != http.MethodGet {
		fail(c, http.StatusNotFound, "нет такой страницы")
		return
	}
	path := c.Request.URL.Path
	if path == Prefix {
		c.Redirect(http.StatusMovedPermanently, Prefix+"/")
		return
	}
	name := strings.Trim(strings.TrimPrefix(path, Prefix), "/")
	if name == "" {
		name = "index.html"
	}
	raw, err := fs.ReadFile(s.Web, name)
	if err != nil {
		fail(c, http.StatusNotFound, "нет такой страницы")
		return
	}
	c.Header("Cache-Control", "no-cache")
	if strings.HasPrefix(name, "assets/") {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(raw))
}
