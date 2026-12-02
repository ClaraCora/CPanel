package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"cpanel/internal/domain"
	"cpanel/internal/store"
)

func TestDailyTrafficBreakdownMatchesOverviewPostgres(t *testing.T) {
	_, pool, handler := consistencyPostgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO machines(id,name) VALUES('mch_traffic','Traffic');
		INSERT INTO nodes(id,machine_id,name,protocol,server_port) VALUES
			('nod_a','mch_traffic','Node A','vless',443),('nod_b','mch_traffic','Node B','vless',444);
		INSERT INTO users(id,name,uuid,subscription_token_hash,subscription_token_prefix,status) VALUES
			('usr_a','User A','0730136e-3e26-4d44-99e1-61e15e520418','test-a','test-a','active'),
			('usr_b','User B','cd7c03a3-85bf-4c61-99fd-f34942f3a4a2','test-b','test-b','archived');
	`); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(loc).AddDate(0, 0, -1)
	date := day.Format(time.DateOnly)
	historyDate := day.AddDate(0, 0, -28).Format(time.DateOnly)
	for _, sql := range []string{
		`INSERT INTO traffic_daily(day,user_id,node_id,upload_bytes,download_bytes) VALUES
			($1::date,'usr_a','nod_a',10,20),($1::date,'usr_a','nod_b',30,40),
			($1::date,'usr_b','nod_a',50,60),($1::date-1,'usr_a','nod_b',0,0),
			($1::date+1,'usr_b','nod_b',1000,2000)`,
		`INSERT INTO imported_user_traffic_daily(day,user_id,upload_bytes,download_bytes) VALUES($1,'usr_a',7,8)`,
		`INSERT INTO imported_node_traffic_daily(day,node_id,upload_bytes,download_bytes) VALUES($1::date,'nod_b',9,12),($1::date-3,'nod_b',3,4)`,
	} {
		if _, err := pool.Exec(ctx, sql, date); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		`INSERT INTO traffic_daily(day,user_id,node_id,upload_bytes,download_bytes) VALUES
			($1::date,'usr_a','nod_a',10,20),($1::date,'usr_a','nod_b',30,40),
			($1::date,'usr_b','nod_a',50,60),($1::date-6,'usr_a','nod_a',0,0),
			($1::date-7,'usr_a','nod_a',900,900),($1::date+1,'usr_a','nod_a',900,900)`,
		`INSERT INTO imported_user_traffic_daily(day,user_id,upload_bytes,download_bytes) VALUES($1,'usr_a',7,8)`,
		`INSERT INTO imported_node_traffic_daily(day,node_id,upload_bytes,download_bytes) VALUES($1,'nod_b',9,12)`,
	} {
		if _, err := pool.Exec(ctx, sql, historyDate); err != nil {
			t.Fatal(err)
		}
	}
	const route = "/ca/ht/zl/ll"
	const weekRoute = route + "/qs"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, route+"?day="+date+"&dimension=user", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated access: %d", response.Code)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, weekRoute+"?end_day="+historyDate, nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated historical week: %d", response.Code)
	}
	invalidWeek := consistencyCall(handler, http.MethodGet, weekRoute+"?end_day=2026-02-30", "", "", "")
	if invalidWeek.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid historical week: %d %s", invalidWeek.Code, invalidWeek.Body)
	}

	for _, query := range []string{
		"?day=2026-02-30&dimension=user",
		"?day=0000-12-31&dimension=user",
		"?day=" + date + "&dimension=other",
		"?day=" + date + "&dimension=user&parent=%00",
		"?day=" + date + "&dimension=user&detail_page=2147483648",
	} {
		response := consistencyCall(handler, http.MethodGet, route+query, "", "", "")
		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", query, response.Code, response.Body)
		}
	}
	get := func(target string, destination any) {
		t.Helper()
		response := consistencyCall(handler, http.MethodGet, target, "", "", "")
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", target, response.Code, response.Body)
		}
		if response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s should not be cached", target)
		}
		if err := json.Unmarshal(response.Body.Bytes(), &struct{ Data any }{Data: destination}); err != nil {
			t.Fatal(err)
		}
	}
	load := func(date, dimension, extra string) store.DailyTrafficBreakdown {
		t.Helper()
		var result store.DailyTrafficBreakdown
		query := url.Values{"day": {date}, "dimension": {dimension}}
		get(route+"?"+query.Encode()+extra, &result)
		return result
	}
	amounts := func(up, down int64) domain.TrafficSummary {
		return domain.TrafficSummary{UploadBytes: up, DownloadBytes: down, TotalBytes: up + down}
	}
	var overview domain.Overview
	get("/ca/ht/zl", &overview)
	var chart domain.TrafficSummary
	for _, sample := range overview.TrafficWeek {
		if sample.Day.Format(time.DateOnly) == date {
			chart = amounts(sample.UploadBytes, sample.DownloadBytes)
		}
	}
	if chart != amounts(97, 128) || len(overview.TrafficWeek) != 3 {
		t.Fatalf("unexpected overview week: %+v", overview.TrafficWeek)
	}
	var historicalWeek []domain.DailyTraffic
	get(weekRoute+"?end_day="+historyDate, &historicalWeek)
	if len(historicalWeek) != 2 || historicalWeek[0].Day.Format(time.DateOnly) != historyDate ||
		historicalWeek[1].Day.Format(time.DateOnly) != day.AddDate(0, 0, -34).Format(time.DateOnly) ||
		amounts(historicalWeek[1].UploadBytes, historicalWeek[1].DownloadBytes) != amounts(0, 0) ||
		amounts(historicalWeek[0].UploadBytes, historicalWeek[0].DownloadBytes) != chart {
		t.Fatalf("unexpected historical week: %+v", historicalWeek)
	}

	for _, tc := range []struct {
		dimension, parent, first, second string
		dimensionTotal, imported         domain.TrafficSummary
	}{
		{"user", "usr_a", "nod_b", "nod_a", chart, amounts(7, 8)},
		{"node", "nod_a", "usr_b", "usr_a", amounts(99, 132), amounts(9, 12)},
	} {
		for _, selectedDate := range []string{date, historyDate} {
			t.Run(tc.dimension+"/"+selectedDate, func(t *testing.T) {
				result := load(selectedDate, tc.dimension, "&parent="+tc.parent)
				if result.Chart == nil || *result.Chart != chart || result.Dimension != tc.dimensionTotal ||
					result.Imported != tc.imported || result.Total != 2 || len(result.Items) != 2 {
					t.Fatalf("unexpected breakdown: %+v", result)
				}
				var up, down int64
				for _, item := range result.Items {
					up += item.UploadBytes
					down += item.DownloadBytes
				}
				if amounts(up, down) != result.Dimension {
					t.Fatalf("group sum %d/%d differs from %+v", up, down, result.Dimension)
				}
				if result.Details == nil || len(result.Details.Items) != 2 || result.Details.Items[0].ID != tc.first || result.Details.Items[1].ID != tc.second {
					t.Fatalf("unexpected child rows: %+v", result.Details)
				}
				up, down = 0, 0
				for _, item := range result.Details.Items {
					up += item.UploadBytes
					down += item.DownloadBytes
				}
				for _, item := range result.Items {
					if item.ID == tc.parent && amounts(up+item.Imported.UploadBytes, down+item.Imported.DownloadBytes) !=
						amounts(item.UploadBytes, item.DownloadBytes) {
						t.Fatalf("child sum %d/%d and imported %+v differ from %+v", up, down, item.Imported, item)
					}
				}
			})
		}
	}

	paged := load(date, "node", "&parent=nod_a&page_size=1&detail_page=2")
	if !paged.HasMore || len(paged.Items) != 1 || paged.Items[0].ID != "nod_a" ||
		paged.Details == nil || len(paged.Details.Items) != 1 || paged.Details.Items[0].ID != "usr_a" || paged.Details.HasMore {
		t.Fatalf("unexpected paged breakdown: %+v / %+v", paged, paged.Details)
	}
	offPage := load(date, "node", "&parent=nod_a&page_size=1&page=2")
	if offPage.HasMore || len(offPage.Items) != 1 || offPage.Items[0].ID != "nod_b" || offPage.Details != nil {
		t.Fatalf("unexpected off-page parent: %+v", offPage)
	}
	outOfRange := load(date, "node", "&page=2147483647&page_size=100")
	if outOfRange.HasMore || len(outOfRange.Items) != 0 || outOfRange.Total != 2 {
		t.Fatalf("unexpected out-of-range page: %+v", outOfRange)
	}
	zero := load(day.AddDate(0, 0, -1).Format(time.DateOnly), "user", "&parent=usr_a")
	if zero.Chart == nil || *zero.Chart != amounts(0, 0) || len(zero.Items) != 1 ||
		zero.Details == nil || len(zero.Details.Items) != 1 || zero.Details.Items[0].TotalBytes != 0 {
		t.Fatalf("unexpected zero sample: %+v", zero)
	}
	empty := load(day.AddDate(0, 0, -2).Format(time.DateOnly), "user", "")
	if empty.Chart != nil || empty.Total != 0 || empty.Items == nil {
		t.Fatalf("unexpected empty day: %+v", empty)
	}
	onlyImported := load(day.AddDate(0, 0, -3).Format(time.DateOnly), "node", "&parent=nod_b")
	if onlyImported.Chart != nil || onlyImported.Dimension != amounts(3, 4) || onlyImported.Imported != onlyImported.Dimension ||
		onlyImported.Details == nil || onlyImported.Details.Total != 0 {
		t.Fatalf("unexpected node-only import: %+v", onlyImported)
	}
}
