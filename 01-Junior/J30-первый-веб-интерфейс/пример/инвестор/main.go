package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

var page = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="ru"><meta charset="utf-8"><title>Оценка</title>
<h1>Оценка на {{.Day}}</h1>
{{range .Positions}}<p>{{.Ticker}}: {{.Quantity}} шт., {{.Value}} коп.</p>
{{else}}<p>Отчёта пока нет</p>{{end}}
<p>Итого: {{.Total}} коп.</p>
{{if .Message}}<p>{{.Message}}</p>{{end}}
<form method="post" enctype="multipart/form-data">
<label>Отчёт CSV <input type="file" name="report" required></label>
<button>Сохранить на {{.Day}}</button></form></html>`))

type reportPage struct {
	Snapshot
	Day     string
	Message string
}

func unavailable(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "отчёт временно недоступен", http.StatusServiceUnavailable)
}

func main() {
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/reports/{day}", func(w http.ResponseWriter, r *http.Request) {
		day := r.PathValue("day")
		if _, err := time.Parse("2006-01-02", day); err != nil {
			http.Error(w, "нужна дата ГГГГ-ММ-ДД", http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodGet:
			show(w, r, db, day, http.StatusOK, "")
		case http.MethodPost:
			save(w, r, db, day)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "ожидается GET или POST", http.StatusMethodNotAllowed)
		}
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8081", mux))
}

func show(w http.ResponseWriter, r *http.Request, db *sql.DB, day string, status int, message string) {
	data := reportPage{Day: day, Message: message}
	var body []byte
	err := db.QueryRowContext(r.Context(), "SELECT body FROM report_days WHERE day=$1", day).Scan(&body)
	if err == nil {
		err = json.Unmarshal(body, &data.Snapshot)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		unavailable(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := page.Execute(w, data); err != nil {
		log.Print(err)
	}
}

func save(w http.ResponseWriter, r *http.Request, db *sql.DB, day string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	f, _, err := r.FormFile("report")
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			http.Error(w, "форма больше 1 МиБ", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "требуется CSV в поле report", http.StatusBadRequest)
		return
	}
	defer f.Close()
	result, err := readReport(f)
	if err != nil {
		show(w, r, db, day, http.StatusUnprocessableEntity, err.Error())
		return
	}
	body, err := json.Marshal(result)
	if err != nil {
		unavailable(w, err)
		return
	}
	_, err = db.ExecContext(r.Context(), `INSERT INTO report_days(day,body) VALUES ($1,$2)
		ON CONFLICT (day) DO UPDATE SET body=EXCLUDED.body`, day, string(body))
	if err != nil {
		unavailable(w, err)
		return
	}
	http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
}
