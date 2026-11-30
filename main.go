package main

import (
	"fmt"
	"html/template"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type Bid struct {
	Bidder string
	Amount float64
}

type Lot struct {
	ID          int
	Brand       string
	Model       string
	Year        int
	Mileage     int
	City        string
	StartPrice  float64
	Price       float64
	Winner      string
	History     []Bid
	EndTime     time.Time
	SecondsLeft int
	IsClosed    bool
}

var lots []Lot

func pack(s string) string {
	s = strings.Join(strings.Fields(s), "_")
	s = strings.ReplaceAll(s, ":", "_")
	s = strings.ReplaceAll(s, ",", "_")
	if s == "" {
		return "-"
	}
	return s
}

func unpack(s string) string {
	if s == "-" {
		return ""
	}
	return strings.ReplaceAll(s, "_", " ")
}

func saveLots() {
	var lines []string
	for _, l := range lots {
		var hist []string
		for _, b := range l.History {
			hist = append(hist, fmt.Sprintf("%s:%.2f", pack(b.Bidder), b.Amount))
		}
		histStr := "-"
		if len(hist) > 0 {
			histStr = strings.Join(hist, ",")
		}
		line := fmt.Sprintf("%d %s %s %d %d %s %.2f %.2f %s %d %t %s",
			l.ID, pack(l.Brand), pack(l.Model), l.Year, l.Mileage, pack(l.City),
			l.StartPrice, l.Price, pack(l.Winner), l.EndTime.Unix(), l.IsClosed, histStr)
		lines = append(lines, line)
	}
	os.WriteFile("auction.txt", []byte(strings.Join(lines, "\n")), 0644)
}

func loadLots() {
	data, err := os.ReadFile("auction.txt")
	if err != nil {
		return
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var l Lot
		var brand, model, city, winner, histStr string
		var endUnix int64
		n, _ := fmt.Sscanf(line, "%d %s %s %d %d %s %f %f %s %d %t %s",
			&l.ID, &brand, &model, &l.Year, &l.Mileage, &city,
			&l.StartPrice, &l.Price, &winner, &endUnix, &l.IsClosed, &histStr)
		if n != 12 {
			continue
		}
		l.Brand = unpack(brand)
		l.Model = unpack(model)
		l.City = unpack(city)
		l.Winner = unpack(winner)
		if endUnix > 0 {
			l.EndTime = time.Unix(endUnix, 0)
		}
		if histStr != "-" {
			for _, item := range strings.Split(histStr, ",") {
				var b Bid
				item = strings.Replace(item, ":", " ", 1)
				if m, _ := fmt.Sscanf(item, "%s %f", &b.Bidder, &b.Amount); m == 2 {
					b.Bidder = unpack(b.Bidder)
					l.History = append(l.History, b)
				}
			}
		}
		lots = append(lots, l)
	}
}

func checkTimers() {
	now := time.Now()
	changed := false
	for i := range lots {
		if !lots[i].IsClosed && !lots[i].EndTime.IsZero() && !now.Before(lots[i].EndTime) {
			lots[i].IsClosed = true
			changed = true
		}
	}
	if changed {
		saveLots()
	}
}

const page = `
<!DOCTYPE html>
<html lang="ru">
<head>
	<meta charset="UTF-8">
	<meta name="viewport" content="width=device-width, initial-scale=1.0">
	<title>Авто-Аукцион</title>
	<link rel="stylesheet" href="/style.css">
	<script src="https://unpkg.com"></script>
</head>
<body>
	<nav class="nav-bar">
		<div class="nav-content">
			<div class="nav-title">
				<i data-lucide="car" style="width: 18px; height: 18px; color: var(--tint);"></i>
				<span>Авто-Аукцион</span>
			</div>
			<button type="button" class="nav-action" onclick="document.getElementById('modal').showModal()">
				<i data-lucide="plus" style="width: 18px; height: 18px;"></i>
				<span>Добавить</span>
			</button>
		</div>
	</nav>

	<div class="wrapper">
		<h1 class="large-title">Торги</h1>

		<div class="section-caption">Фильтры</div>
		<div class="ios-group">
			<form action="/" method="GET">
				<div class="filter-grid">
					<input type="text" name="brand" placeholder="Марка">
					<input type="text" name="model" placeholder="Модель">
					<input type="number" name="year" placeholder="Год">
					<input type="number" name="mileage" placeholder="Пробег до">
					<input type="text" name="city" placeholder="Город">
					<input type="number" step="0.01" name="price" placeholder="Начальная цена до">
				</div>
				<div class="btn-row">
					<button type="submit" class="btn btn-tint"><i data-lucide="search"></i> Найти</button>
					<a href="/" style="text-decoration: none;"><button type="button" class="btn btn-gray">Сброс</button></a>
				</div>
			</form>
		</div>

		<dialog id="modal">
			<form action="/add" method="POST">
				<div class="sheet-header">
					<button type="button" class="sheet-link" onclick="document.getElementById('modal').close()">Отмена</button>
					<span class="sheet-title">Новый лот</span>
					<button type="submit" class="sheet-link bold">Готово</button>
				</div>
				<div class="sheet-body">
					<div class="sheet-fields">
						<input type="text" name="brand" placeholder="Марка" required>
						<input type="text" name="model" placeholder="Модель" required>
						<input type="number" name="year" placeholder="Год выпуска" required>
						<input type="number" name="mileage" placeholder="Пробег (км)" required>
						<input type="text" name="city" placeholder="Город" required>
						<input type="number" step="0.01" name="price" placeholder="Начальная цена (₽)" required>
					</div>
				</div>
			</form>
		</dialog>

		<div class="section-caption">Лоты · {{len .}}</div>

		{{if not .}}
			<div class="empty-state">
				<i data-lucide="car-front" style="width: 28px; height: 28px; color: var(--label-tertiary);"></i>
				<p>Автомобилей пока нет</p>
			</div>
		{{end}}

		{{range .}}
		<div class="lot-card {{if .IsClosed}}is-closed{{end}}">
			<div class="lot-header">
				<div>
					<div class="lot-meta-top">Лот #{{.ID}}</div>
					<div class="lot-title">{{.Brand}} {{.Model}} ({{.Year}} г.)</div>
				</div>
				<div>
					{{if .IsClosed}}
						<span class="status-badge status-closed"><i data-lucide="lock"></i> Торги закрыты</span>
					{{else if .Winner}}
						<span class="status-badge status-live"><i data-lucide="clock"></i> <span id="t-{{.ID}}">02:00</span></span>
						<script>
							(function() {
								var s = {{.SecondsLeft}}, el = document.getElementById('t-{{.ID}}');
								function tick() {
									if (s <= 0) { el.textContent = '00:00'; location.reload(); return; }
									el.textContent = String(Math.floor(s / 60)).padStart(2, '0') + ':' + String(s % 60).padStart(2, '0');
									s--;
								}
								tick();
								setInterval(tick, 1000);
							})();
						</script>
					{{else}}
						<span class="status-badge status-idle"><i data-lucide="clock"></i> 02:00</span>
					{{end}}
				</div>
			</div>

			<div class="lot-sub">
				<span><i data-lucide="gauge"></i> {{.Mileage}} км</span>
				<span><i data-lucide="map-pin"></i> {{.City}}</span>
			</div>

			<div class="divider"></div>

			<div class="metrics">
				<div>
					<div class="metric-label">Начальная цена</div>
					<div class="metric-value">{{printf "%.2f" .StartPrice}} ₽</div>
				</div>
				{{if .Winner}}
				<div>
					<div class="metric-label">Текущая ставка</div>
					<div class="metric-value tint">{{printf "%.2f" .Price}} ₽</div>
				</div>
				{{end}}
				<div>
					<div class="metric-label">Лидер</div>
					<div class="metric-value leader">{{if .Winner}}{{.Winner}}{{else}}Нет{{end}}</div>
				</div>
			</div>

			{{if not .IsClosed}}
				<form action="/bid" method="POST" class="bid-bar">
					<input type="hidden" name="id" value="{{.ID}}">
					<input type="text" name="bidder" placeholder="Ваше имя" required>
					<input type="number" step="0.01" name="amount" placeholder="Новая цена" required>
					<button type="submit" class="btn btn-tint"><i data-lucide="trending-up"></i> Перебить</button>
				</form>
			{{end}}

			{{if .History}}
				<div class="history-block">
					<div class="history-caption"><i data-lucide="history"></i> История ставок</div>
					{{range .History}}
						<div class="history-row">
							<span>{{.Bidder}}</span>
							<span class="history-amount">{{printf "%.2f" .Amount}} ₽</span>
						</div>
					{{end}}
				</div>
			{{end}}
		</div>
		{{end}}
	</div>

	<script>lucide.createIcons();</script>
</body>
</html>
`

func homePage(w http.ResponseWriter, r *http.Request) {
	checkTimers()

	q := r.URL.Query()
	brand := strings.ToLower(strings.TrimSpace(q.Get("brand")))
	model := strings.ToLower(strings.TrimSpace(q.Get("model")))
	city := strings.ToLower(strings.TrimSpace(q.Get("city")))
	year, errY := strconv.Atoi(q.Get("year"))
	mileage, errM := strconv.Atoi(q.Get("mileage"))
	price, errP := strconv.ParseFloat(q.Get("price"), 64)

	var list []Lot
	for _, lot := range lots {
		if brand != "" && !strings.Contains(strings.ToLower(lot.Brand), brand) {
			continue
		}
		if model != "" && !strings.Contains(strings.ToLower(lot.Model), model) {
			continue
		}
		if city != "" && !strings.Contains(strings.ToLower(lot.City), city) {
			continue
		}
		if q.Get("year") != "" && errY == nil && lot.Year != year {
			continue
		}
		if q.Get("mileage") != "" && errM == nil && lot.Mileage > mileage {
			continue
		}
		if q.Get("price") != "" && errP == nil && lot.StartPrice > price {
			continue
		}
		if !lot.EndTime.IsZero() {
			lot.SecondsLeft = max(0, int(time.Until(lot.EndTime).Seconds()))
		}
		list = append(list, lot)
	}

	template.Must(template.New("s").Parse(page)).Execute(w, list)
}

func addLot(w http.ResponseWriter, r *http.Request) {
	brand := strings.TrimSpace(r.FormValue("brand"))
	model := strings.TrimSpace(r.FormValue("model"))
	city := strings.TrimSpace(r.FormValue("city"))
	year, _ := strconv.Atoi(r.FormValue("year"))
	mileage, _ := strconv.Atoi(r.FormValue("mileage"))
	price, _ := strconv.ParseFloat(r.FormValue("price"), 64)

	if brand != "" && model != "" && price >= 0 {
		lots = append(lots, Lot{
			ID:         len(lots) + 1,
			Brand:      brand,
			Model:      model,
			Year:       year,
			Mileage:    mileage,
			City:       city,
			StartPrice: price,
			Price:      price,
		})
		saveLots()
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func makeBid(w http.ResponseWriter, r *http.Request) {
	checkTimers()

	id, _ := strconv.Atoi(r.FormValue("id"))
	bidder := strings.TrimSpace(r.FormValue("bidder"))

	amount, _ := strconv.ParseFloat(r.FormValue("amount"), 64)
	for i := range lots {
		if lots[i].ID == id && !lots[i].IsClosed && amount > lots[i].Price && bidder != "" {
			lots[i].EndTime = time.Now().Add(2 * time.Minute)
			lots[i].Price = amount
			lots[i].Winner = bidder
			lots[i].History = append(lots[i].History, Bid{Bidder: bidder, Amount: amount})
			saveLots()
		}
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func main() {
	loadLots()
	http.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "style.css")
	})
	http.HandleFunc("/", homePage)
	http.HandleFunc("/add", addLot)
	http.HandleFunc("/bid", makeBid)
	fmt.Println("Сервер: http://localhost:8090")
	http.ListenAndServe(":8090", nil)
}