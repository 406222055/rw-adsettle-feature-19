package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const dataFile = "data/campaigns.json"

type Campaign struct {
	ID               int64      `json:"id"`
	ClientName       string     `json:"clientName"`
	CampaignName     string     `json:"campaignName"`
	Channel          string     `json:"channel"`
	StartDate        string     `json:"startDate"`
	EndDate          string     `json:"endDate"`
	UnitPrice        float64    `json:"unitPrice"`
	QuotedQuantity   int64      `json:"quotedQuantity"`
	QuoteAmount      float64    `json:"quoteAmount"`
	ExecutedQuantity int64      `json:"executedQuantity"`
	ExecutionNote    string     `json:"executionNote"`
	SettlementAmount float64    `json:"settlementAmount"`
	SettlementStatus string     `json:"settlementStatus"`
	Status           string     `json:"status"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	SettledAt        *time.Time `json:"settledAt,omitempty"`
}

type Store struct {
	mu        sync.Mutex
	NextID    int64      `json:"nextId"`
	Campaigns []Campaign `json:"campaigns"`
}

type CampaignRequest struct {
	ClientName     string  `json:"clientName"`
	CampaignName   string  `json:"campaignName"`
	Channel        string  `json:"channel"`
	StartDate      string  `json:"startDate"`
	EndDate        string  `json:"endDate"`
	UnitPrice      float64 `json:"unitPrice"`
	QuotedQuantity int64   `json:"quotedQuantity"`
}

type ExecutionRequest struct {
	ExecutedQuantity int64  `json:"executedQuantity"`
	ExecutionNote    string `json:"executionNote"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

func main() {
	initLog()

	store, err := loadStore()
	if err != nil {
		log.Fatalf("load store: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/campaigns", store.handleCampaigns)
	mux.HandleFunc("/api/campaigns/", store.handleCampaignByID)

	frontend := filepath.Join("..", "frontend")
	mux.Handle("/", http.FileServer(http.Dir(frontend)))

	addr := "127.0.0.1:8096"
	log.Printf("listening on http://%s", addr)
	if err := http.ListenAndServe(addr, logRequest(mux)); err != nil {
		log.Fatal(err)
	}
}

func initLog() {
	file, err := os.OpenFile("server.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	log.SetOutput(file)
	log.SetFlags(log.LstdFlags | log.Lshortfile)
}

func loadStore() (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dataFile), 0755); err != nil {
		return nil, err
	}
	store := &Store{Campaigns: seedCampaigns()}
	raw, err := os.ReadFile(dataFile)
	if errors.Is(err, os.ErrNotExist) {
		return store, store.saveLocked()
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return store, store.saveLocked()
	}
	if err := json.Unmarshal(raw, store); err != nil {
		return nil, err
	}
	store.ensureNextID()
	return store, nil
}

func seedCampaigns() []Campaign {
	now := time.Now().Add(-2 * time.Hour).UTC()
	return []Campaign{
		{
			ID:               1,
			ClientName:       "北辰生鲜",
			CampaignName:     "六月搜索投放",
			Channel:          "搜索广告",
			StartDate:        "2026-06-10",
			EndDate:          "2026-06-24",
			UnitPrice:        4.8,
			QuotedQuantity:   12000,
			QuoteAmount:      57600,
			ExecutedQuantity: 9800,
			ExecutionNote:    "已完成截至昨日的搜索点击交付。",
			SettlementAmount: 47040,
			SettlementStatus: "pending",
			Status:           "executing",
			CreatedAt:        now,
			UpdatedAt:        now,
		},
		{
			ID:               2,
			ClientName:       "都会健身",
			CampaignName:     "会员 App 召回投放",
			Channel:          "信息流广告",
			StartDate:        "2026-06-01",
			EndDate:          "2026-06-18",
			UnitPrice:        2.2,
			QuotedQuantity:   30000,
			QuoteAmount:      66000,
			ExecutedQuantity: 31500,
			ExecutionNote:    "超量投放已由客户经理确认。",
			SettlementAmount: 69300,
			SettlementStatus: "confirmed",
			Status:           "settled",
			CreatedAt:        now.Add(-72 * time.Hour),
			UpdatedAt:        now,
			SettledAt:        ptrTime(now),
		},
	}
}

func (s *Store) handleCampaigns(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listCampaigns(w, r)
	case http.MethodPost:
		s.createCampaign(w, r)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, ErrorResponse{Error: "不支持的请求方法"})
	}
}

func (s *Store) listCampaigns(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	items := append([]Campaign(nil), s.Campaigns...)
	sort.Slice(items, func(i, j int) bool {
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
	writeJSON(w, http.StatusOK, map[string]any{"campaigns": items})
}

func (s *Store) createCampaign(w http.ResponseWriter, r *http.Request) {
	var req CampaignRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "请求体不是有效的 JSON"})
		return
	}
	if err := validateCampaign(req); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	now := time.Now().UTC()
	campaign := Campaign{
		ClientName:       strings.TrimSpace(req.ClientName),
		CampaignName:     strings.TrimSpace(req.CampaignName),
		Channel:          strings.TrimSpace(req.Channel),
		StartDate:        req.StartDate,
		EndDate:          req.EndDate,
		UnitPrice:        roundMoney(req.UnitPrice),
		QuotedQuantity:   req.QuotedQuantity,
		QuoteAmount:      roundMoney(req.UnitPrice * float64(req.QuotedQuantity)),
		SettlementStatus: "none",
		Status:           "quoted",
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	s.mu.Lock()
	campaign.ID = s.NextID
	s.NextID++
	s.Campaigns = append(s.Campaigns, campaign)
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "报价保存失败"})
		return
	}

	writeJSON(w, http.StatusCreated, campaign)
}

func (s *Store) handleCampaignByID(w http.ResponseWriter, r *http.Request) {
	id, action, err := parseCampaignPath(r.URL.Path)
	if err != nil {
		writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "资源不存在"})
		return
	}

	switch {
	case r.Method == http.MethodPut && action == "execution":
		s.updateExecution(w, r, id)
	case r.Method == http.MethodPost && action == "start":
		s.startExecution(w, id)
	case r.Method == http.MethodPost && action == "settlement":
		s.generateSettlement(w, id)
	case r.Method == http.MethodPost && action == "confirm":
		s.confirmSettlement(w, id)
	default:
		writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "资源不存在"})
	}
}

func (s *Store) startExecution(w http.ResponseWriter, id int64) {
	now := time.Now().UTC()
	s.mu.Lock()
	item, ok := s.findLocked(id)
	if !ok {
		s.mu.Unlock()
		writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "投放活动不存在"})
		return
	}
	if item.Status != "quoted" {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "当前活动状态不是已报价，无法手动切换执行中"})
		return
	}

	today := now.Format("2006-01-02")
	todayTime, _ := time.Parse("2006-01-02", today)
	startTime, err := time.Parse("2006-01-02", item.StartDate)
	if err != nil {
		s.mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "活动开始日期格式错误"})
		return
	}
	endTime, err := time.Parse("2006-01-02", item.EndDate)
	if err != nil {
		s.mu.Unlock()
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "活动结束日期格式错误"})
		return
	}

	if todayTime.Before(startTime) {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: fmt.Sprintf("当前日期未到投放周期，投放开始日期为 %s", item.StartDate)})
		return
	}
	if todayTime.After(endTime) {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: fmt.Sprintf("当前日期已超出投放周期，投放结束日期为 %s", item.EndDate)})
		return
	}

	item.Status = "executing"
	item.UpdatedAt = now
	updated := *item
	err = s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "状态切换保存失败"})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Store) updateExecution(w http.ResponseWriter, r *http.Request, id int64) {
	var req ExecutionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "请求体不是有效的 JSON"})
		return
	}
	if req.ExecutedQuantity < 0 {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "执行数量不能为负数"})
		return
	}
	note := strings.TrimSpace(req.ExecutionNote)
	if req.ExecutedQuantity > 0 && note == "" {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "登记执行数量时必须填写执行说明"})
		return
	}

	s.mu.Lock()
	item, ok := s.findLocked(id)
	if !ok {
		s.mu.Unlock()
		writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "投放活动不存在"})
		return
	}
	if item.Status == "settled" {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "已结算活动不能再修改执行数据"})
		return
	}
	item.ExecutedQuantity = req.ExecutedQuantity
	item.ExecutionNote = note
	item.SettlementAmount = roundMoney(float64(req.ExecutedQuantity) * item.UnitPrice)
	item.SettlementStatus = "pending"
	item.Status = "executing"
	item.UpdatedAt = time.Now().UTC()
	updated := *item
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "执行数据保存失败"})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Store) generateSettlement(w http.ResponseWriter, id int64) {
	s.mu.Lock()
	item, ok := s.findLocked(id)
	if !ok {
		s.mu.Unlock()
		writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "投放活动不存在"})
		return
	}
	if item.ExecutedQuantity <= 0 {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "请先登记执行数量再生成结算"})
		return
	}
	if item.Status == "settled" {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "该结算已确认"})
		return
	}
	item.SettlementAmount = roundMoney(float64(item.ExecutedQuantity) * item.UnitPrice)
	item.SettlementStatus = "pending"
	item.Status = "settlement_pending"
	item.UpdatedAt = time.Now().UTC()
	updated := *item
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "结算保存失败"})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Store) confirmSettlement(w http.ResponseWriter, id int64) {
	now := time.Now().UTC()
	s.mu.Lock()
	item, ok := s.findLocked(id)
	if !ok {
		s.mu.Unlock()
		writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "投放活动不存在"})
		return
	}
	if item.SettlementAmount <= 0 || item.SettlementStatus == "none" {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, ErrorResponse{Error: "请先生成结算再确认"})
		return
	}
	item.SettlementStatus = "confirmed"
	item.Status = "settled"
	item.SettledAt = &now
	item.UpdatedAt = now
	updated := *item
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, ErrorResponse{Error: "结算确认保存失败"})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Store) findLocked(id int64) (*Campaign, bool) {
	for i := range s.Campaigns {
		if s.Campaigns[i].ID == id {
			return &s.Campaigns[i], true
		}
	}
	return nil, false
}

func (s *Store) saveLocked() error {
	s.ensureNextID()
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(dataFile, raw, 0644)
}

func (s *Store) ensureNextID() {
	var maxID int64
	for _, item := range s.Campaigns {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	if s.NextID <= maxID {
		s.NextID = maxID + 1
	}
	if s.NextID < 1 {
		s.NextID = 1
	}
}

func validateCampaign(req CampaignRequest) error {
	if strings.TrimSpace(req.ClientName) == "" {
		return errors.New("客户名称不能为空")
	}
	if strings.TrimSpace(req.CampaignName) == "" {
		return errors.New("投放活动不能为空")
	}
	if strings.TrimSpace(req.Channel) == "" {
		return errors.New("投放渠道不能为空")
	}
	if req.UnitPrice <= 0 {
		return errors.New("执行单价必须大于 0")
	}
	if req.QuotedQuantity <= 0 {
		return errors.New("报价数量必须大于 0")
	}
	start, err := time.Parse("2006-01-02", req.StartDate)
	if err != nil {
		return errors.New("开始日期必须使用 YYYY-MM-DD")
	}
	end, err := time.Parse("2006-01-02", req.EndDate)
	if err != nil {
		return errors.New("结束日期必须使用 YYYY-MM-DD")
	}
	if end.Before(start) {
		return errors.New("结束日期不能早于开始日期")
	}
	return nil
}

func parseCampaignPath(path string) (int64, string, error) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 4 || parts[0] != "api" || parts[1] != "campaigns" {
		return 0, "", errors.New("invalid path")
	}
	id, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || id <= 0 {
		return 0, "", errors.New("invalid id")
	}
	return id, parts[3], nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

func roundMoney(value float64) float64 {
	return math.Round(value*100) / 100
}

func ptrTime(t time.Time) *time.Time {
	return &t
}

func (c Campaign) String() string {
	return fmt.Sprintf("%s #%d", c.CampaignName, c.ID)
}
