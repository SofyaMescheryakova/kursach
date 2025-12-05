package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

// Структуры данных
type WeatherData struct {
	Type          string        `json:"type"`
	City          string        `json:"city"`
	Country       string        `json:"country"`
	Temperature   int           `json:"temperature"`
	FeelsLike     int           `json:"feels_like"`
	Description   string        `json:"description"`
	Humidity      int           `json:"humidity"`
	Pressure      int           `json:"pressure"`
	WindSpeed     int           `json:"wind_speed"`
	Precipitation Precipitation `json:"precipitation"`
	Icon          string        `json:"icon"`
	Forecast      []DayForecast `json:"forecast,omitempty"`
}

type DayForecast struct {
	Date                     string  `json:"date"`
	DayName                  string  `json:"day_name"`
	TempMax                  int     `json:"temp_max"`
	TempMin                  int     `json:"temp_min"`
	WeatherCode              int     `json:"weather_code"`
	Description              string  `json:"description"`
	Precipitation            float64 `json:"precipitation"`
	PrecipitationProbability int     `json:"precipitation_probability"`
	Icon                     string  `json:"icon"`
}

type Precipitation struct {
	Type        string  `json:"type"`
	Amount      float64 `json:"amount"`
	Intensity   string  `json:"intensity"`
	Description string  `json:"description"`
	Rain        float64 `json:"rain"`
	Snow        float64 `json:"snow"`
}

type SearchHistory struct {
	ID        int       `json:"id"`
	City      string    `json:"city"`
	Country   string    `json:"country"`
	Temp      int       `json:"temp"`
	CreatedAt time.Time `json:"created_at"`
}

type CacheEntry struct {
	Data      WeatherData
	Timestamp time.Time
}

var (
	db           *sql.DB
	weatherCache = make(map[string]CacheEntry)
)

func main() {
	// Подключение к Supabase
	initDatabase()

	// Инициализация таблиц
	initTables()

	// Все эндпоинты
	http.HandleFunc("/api/weather", handleWeather)
	http.HandleFunc("/api/hourly", handleHourly)
	http.HandleFunc("/api/history", handleHistory)
	http.HandleFunc("/api/stats", handleStats)
	http.HandleFunc("/api/admin/cities", handleAdminCities)

	// Фронтенд
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "index.html")
	})
	http.HandleFunc("/script.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		http.ServeFile(w, r, "script.js")
	})
	http.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		http.ServeFile(w, r, "style.css")
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("🚀 Сервер запущен на порту %s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

func initDatabase() {
	dbURL := os.Getenv("DATABASE_URL")

	if dbURL == "" {
		log.Println("⚠️  DATABASE_URL не задан, работаем без БД")
		return
	}

	var err error
	db, err = sql.Open("postgres", dbURL)
	if err != nil {
		log.Printf("❌ Ошибка подключения к БД: %v", err)
		return
	}

	err = db.Ping()
	if err != nil {
		log.Printf("❌ Ошибка ping БД: %v", err)
		db = nil
		return
	}

	log.Println("✅ База данных подключена")
}

func initTables() {
	if db == nil {
		return
	}

	// 1. Таблица истории поиска
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS weather_requests (
			id SERIAL PRIMARY KEY,
			city_name VARCHAR(100),
			country_code VARCHAR(10),
			latitude DECIMAL(9,6),
			longitude DECIMAL(9,6),
			forecast_type VARCHAR(20),
			weather_data JSONB,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			user_ip VARCHAR(45)
		)
	`)
	if err != nil {
		log.Printf("❌ Ошибка создания таблицы weather_requests: %v", err)
	}

	// 2. Таблица кэша
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS weather_cache (
			cache_key VARCHAR(255) PRIMARY KEY,
			city_name VARCHAR(100),
			forecast_type VARCHAR(20),
			weather_data JSONB,
			expires_at TIMESTAMP,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		log.Printf("❌ Ошибка создания таблицы weather_cache: %v", err)
	}

	// 3. Таблица статистики
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS weather_stats (
			id SERIAL PRIMARY KEY,
			city_name VARCHAR(100),
			country_code VARCHAR(10),
			weather_code INTEGER,
			temperature INTEGER,
			description VARCHAR(100),
			request_count INTEGER DEFAULT 1,
			last_requested TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(city_name, weather_code)
		)
	`)
	if err != nil {
		log.Printf("❌ Ошибка создания таблицы weather_stats: %v", err)
	}

	// 4. Таблица быстрых городов
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS fast_cities (
			id SERIAL PRIMARY KEY,
			name VARCHAR(100),
			name_lower VARCHAR(100),
			latitude DECIMAL(9,6),
			longitude DECIMAL(9,6),
			country_code VARCHAR(10),
			country_name VARCHAR(50),
			UNIQUE(name_lower)
		)
	`)
	if err != nil {
		log.Printf("❌ Ошибка создания таблицы fast_cities: %v", err)
	}

	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_fast_cities_lower ON fast_cities(name_lower)`)
	if err != nil {
		log.Printf("⚠️  Ошибка создания индекса idx_fast_cities_lower: %v", err)
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM fast_cities").Scan(&count)
	if count == 0 {
		initFastCities()
	}
}

func initFastCities() {
	if db == nil {
		return
	}

	cities := []struct {
		name, countryCode, countryName string
		latitude, longitude            float64
	}{
		{"Москва", "RU", "Россия", 55.7558, 37.6176},
		{"Санкт-Петербург", "RU", "Россия", 59.9343, 30.3351},
		{"Новосибирск", "RU", "Россия", 55.0084, 82.9357},
		{"Екатеринбург", "RU", "Россия", 56.8389, 60.6057},
		{"Казань", "RU", "Россия", 55.7961, 49.1064},
		{"Сочи", "RU", "Россия", 43.5855, 39.7231},
		{"Краснодар", "RU", "Россия", 45.0355, 38.9753},
		{"Киев", "UA", "Украина", 50.4501, 30.5234},
		{"Минск", "BY", "Беларусь", 53.9045, 27.5615},
		{"Лондон", "GB", "Великобритания", 51.5074, -0.1278},
		{"Париж", "FR", "Франция", 48.8566, 2.3522},
		{"Берлин", "DE", "Германия", 52.5200, 13.4050},
		{"Токио", "JP", "Япония", 35.6762, 139.6503},
		{"Нью-Йорк", "US", "США", 40.7128, -74.0060},
		{"Торонто", "CA", "Канада", 43.6532, -79.3832},
	}

	successCount := 0
	for _, city := range cities {
		_, err := db.Exec(`
			INSERT INTO fast_cities (name, name_lower, latitude, longitude, country_code, country_name)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (name_lower) DO NOTHING`,
			city.name, strings.ToLower(city.name), city.latitude, city.longitude, city.countryCode, city.countryName)

		if err != nil {
			log.Printf("Ошибка добавления города %s: %v", city.name, err)
		} else {
			successCount++
		}
	}

	log.Printf("Добавлено городов в БД: %d/%d", successCount, len(cities))
}

func handleWeather(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	city := r.URL.Query().Get("city")
	forecastType := r.URL.Query().Get("type")

	if city == "" {
		jsonError(w, "Введите название города")
		return
	}

	if forecastType == "" {
		forecastType = "current"
	}

	cacheKey := strings.ToLower(city) + "_" + forecastType
	if entry, exists := weatherCache[cacheKey]; exists {
		if time.Since(entry.Timestamp).Minutes() < 10 {
			json.NewEncoder(w).Encode(entry.Data)
			return
		}
	}

	// Проверка кэша в БД
	if db != nil {
		if dbCached, err := getCachedWeather(cacheKey); err == nil && dbCached != nil {
			weatherCache[cacheKey] = CacheEntry{Data: *dbCached, Timestamp: time.Now()}
			json.NewEncoder(w).Encode(dbCached)
			return
		}
	}

	// Поиск города
	cityData := findCity(city)
	if cityData == nil {
		jsonError(w, "Город '"+city+"' не найден")
		return
	}

	// Получение погоды
	weather, err := fetchWeatherData(cityData, forecastType)
	if err != nil {
		jsonError(w, "Ошибка получения погоды: "+err.Error())
		return
	}

	// Сохраняем в кэши
	weatherCache[cacheKey] = CacheEntry{Data: weather, Timestamp: time.Now()}

	if db != nil {
		go saveWeatherData(cityData, forecastType, weather, getClientIP(r))
	}

	json.NewEncoder(w).Encode(weather)
}

func handleHourly(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	city := r.FormValue("city")
	date := r.FormValue("date")

	if city == "" || date == "" {
		jsonError(w, "Неверные параметры")
		return
	}

	if _, err := time.Parse("2006-01-02", date); err != nil {
		jsonError(w, "Неверный формат даты. Используйте YYYY-MM-DD")
		return
	}

	cityData := findCity(city)
	if cityData == nil {
		jsonError(w, "Город '"+city+"' не найден")
		return
	}

	hourlyData, err := fetchHourlyForecast(cityData, date)
	if err != nil {
		jsonError(w, "Ошибка получения почасового прогноза: "+err.Error())
		return
	}

	if db != nil {
		go saveHourlyRequest(cityData, hourlyData, getClientIP(r))
	}

	json.NewEncoder(w).Encode(hourlyData)
}

func handleHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if db == nil {
		json.NewEncoder(w).Encode([]SearchHistory{})
		return
	}

	limit := 10
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil {
			limit = l
		}
	}

	rows, err := db.Query(`
		SELECT id, city_name, country_code, forecast_type, created_at 
		FROM weather_requests 
		ORDER BY created_at DESC 
		LIMIT $1
	`, limit)
	if err != nil {
		jsonError(w, "Ошибка получения истории: "+err.Error())
		return
	}
	defer rows.Close()

	var history []map[string]interface{}
	for rows.Next() {
		var id int
		var city, country, forecastType string
		var createdAt time.Time
		rows.Scan(&id, &city, &country, &forecastType, &createdAt)
		history = append(history, map[string]interface{}{
			"id": id, "city": city, "country": country,
			"type": forecastType, "created_at": createdAt,
		})
	}

	json.NewEncoder(w).Encode(map[string]interface{}{"history": history})
}

func handleStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if db == nil {
		jsonError(w, "База данных недоступна")
		return
	}

	stats := make(map[string]interface{})

	// Популярные города
	rows, err := db.Query(`
		SELECT city_name, COUNT(*) 
		FROM weather_requests 
		WHERE created_at >= CURRENT_DATE - INTERVAL '7 days' 
		GROUP BY city_name 
		ORDER BY COUNT(*) DESC 
		LIMIT 10
	`)
	if err == nil {
		defer rows.Close()
		var popularCities []map[string]interface{}
		for rows.Next() {
			var city string
			var count int
			rows.Scan(&city, &count)
			popularCities = append(popularCities, map[string]interface{}{
				"city": city, "count": count,
			})
		}
		stats["popular_cities"] = popularCities
	}

	// Общая статистика
	var totalRequests, uniqueCities int
	var lastRequest time.Time
	db.QueryRow("SELECT COUNT(*), COUNT(DISTINCT city_name), MAX(created_at) FROM weather_requests").
		Scan(&totalRequests, &uniqueCities, &lastRequest)

	stats["total_requests"] = totalRequests
	stats["unique_cities"] = uniqueCities
	if !lastRequest.IsZero() {
		stats["last_request"] = lastRequest.Format("2006-01-02 15:04")
	}

	json.NewEncoder(w).Encode(stats)
}

func handleAdminCities(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if db == nil {
		jsonError(w, "База данных недоступна")
		return
	}

	switch r.Method {
	case "GET":
		rows, err := db.Query("SELECT name, country_name, latitude, longitude FROM fast_cities ORDER BY name")
		if err != nil {
			jsonError(w, err.Error())
			return
		}
		defer rows.Close()

		var cities []map[string]interface{}
		for rows.Next() {
			var name, country string
			var lat, lon float64
			rows.Scan(&name, &country, &lat, &lon)
			cities = append(cities, map[string]interface{}{
				"name": name, "country": country,
				"latitude": lat, "longitude": lon,
			})
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"cities": cities})

	case "POST":
		name := strings.TrimSpace(r.FormValue("name"))
		countryCode := strings.TrimSpace(r.FormValue("country_code"))
		countryName := strings.TrimSpace(r.FormValue("country_name"))
		lat, err1 := strconv.ParseFloat(r.FormValue("latitude"), 64)
		lon, err2 := strconv.ParseFloat(r.FormValue("longitude"), 64)

		if name == "" || countryCode == "" || countryName == "" || err1 != nil || err2 != nil {
			jsonError(w, "Неверные данные")
			return
		}

		_, err := db.Exec(`
			INSERT INTO fast_cities (name, name_lower, latitude, longitude, country_code, country_name)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (name_lower) DO UPDATE SET
			latitude=EXCLUDED.latitude, longitude=EXCLUDED.longitude, 
			country_code=EXCLUDED.country_code, country_name=EXCLUDED.country_name`,
			name, strings.ToLower(name), lat, lon, countryCode, countryName)

		if err != nil {
			jsonError(w, err.Error())
		} else {
			json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
		}
	}
}

// Вспомогательные функции
type CityData struct {
	Latitude, Longitude float64
	Name, CountryCode   string
}

func findCity(city string) *CityData {
	if cityData := getCityFromDB(strings.ToLower(city)); cityData != nil {
		return cityData
	}
	return getCityFromGeocoder(city)
}

func getCityFromDB(cityName string) *CityData {
	if db == nil {
		return nil
	}

	var cityData CityData
	if err := db.QueryRow(`
		SELECT name, latitude, longitude, country_code 
		FROM fast_cities 
		WHERE name_lower = $1 
		LIMIT 1`,
		cityName).Scan(&cityData.Name, &cityData.Latitude, &cityData.Longitude, &cityData.CountryCode); err == nil {
		return &cityData
	}

	rows, err := db.Query(`
		SELECT name, latitude, longitude, country_code 
		FROM fast_cities 
		WHERE name_lower LIKE $1 
		LIMIT 1`,
		"%"+cityName+"%")

	if err != nil {
		return nil
	}
	defer rows.Close()

	if rows.Next() {
		rows.Scan(&cityData.Name, &cityData.Latitude, &cityData.Longitude, &cityData.CountryCode)
		return &cityData
	}
	return nil
}

func getCityFromGeocoder(city string) *CityData {
	client := &http.Client{Timeout: 5 * time.Second}
	url := fmt.Sprintf("https://geocoding-api.open-meteo.com/v1/search?name=%s&count=1&language=ru&format=json",
		url.QueryEscape(city))

	resp, err := client.Get(url)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	var result struct {
		Results []struct {
			Latitude, Longitude float64
			Name, CountryCode   string
		} `json:"results"`
	}

	json.NewDecoder(resp.Body).Decode(&result)

	if len(result.Results) > 0 {
		r := result.Results[0]
		return &CityData{
			Latitude: r.Latitude, Longitude: r.Longitude,
			Name: r.Name, CountryCode: r.CountryCode,
		}
	}
	return nil
}

func fetchWeatherData(cityData *CityData, forecastType string) (WeatherData, error) {
	if forecastType == "weekly" {
		return fetchWeeklyForecast(cityData)
	}
	return fetchCurrentWeather(cityData)
}

func fetchCurrentWeather(cityData *CityData) (WeatherData, error) {
	var data struct {
		Current struct {
			Temperature2M       float64 `json:"temperature_2m"`
			ApparentTemperature float64 `json:"apparent_temperature"`
			PressureMSL         float64 `json:"pressure_msl"`
			WindSpeed10M        float64 `json:"wind_speed_10m"`
			Precipitation       float64 `json:"precipitation"`
			Rain                float64 `json:"rain"`
			Showers             float64 `json:"showers"`
			Snowfall            float64 `json:"snowfall"`
			RelativeHumidity2M  int     `json:"relative_humidity_2m"`
			WeatherCode         int     `json:"weather_code"`
		} `json:"current"`
	}

	url := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%f&longitude=%f&current=temperature_2m,relative_humidity_2m,apparent_temperature,pressure_msl,wind_speed_10m,weather_code,precipitation,rain,showers,snowfall&timezone=auto",
		cityData.Latitude, cityData.Longitude)

	if err := fetchAPI(url, &data); err != nil {
		return WeatherData{}, err
	}

	current := data.Current
	precipInfo := getPrecipitationInfo(current.WeatherCode, current.Precipitation, current.Rain, current.Showers, current.Snowfall)
	description := precipInfo.Description
	if precipInfo.Type == "none" {
		description = getWeatherDescription(current.WeatherCode)
	}

	return WeatherData{
		Type:          "current",
		City:          cityData.Name,
		Country:       getCountryName(cityData.CountryCode),
		Temperature:   int(current.Temperature2M),
		FeelsLike:     int(current.ApparentTemperature),
		Description:   description,
		Humidity:      current.RelativeHumidity2M,
		Pressure:      int(current.PressureMSL),
		WindSpeed:     int(current.WindSpeed10M),
		Precipitation: precipInfo,
		Icon:          getWeatherIcon(current.WeatherCode),
	}, nil
}

func fetchWeeklyForecast(cityData *CityData) (WeatherData, error) {
	var data struct {
		Daily struct {
			Time                        []string  `json:"time"`
			Temperature2MMax            []float64 `json:"temperature_2m_max"`
			Temperature2MMin            []float64 `json:"temperature_2m_min"`
			PrecipitationSum            []float64 `json:"precipitation_sum"`
			WeatherCode                 []int     `json:"weather_code"`
			PrecipitationProbabilityMax []int     `json:"precipitation_probability_max"`
		} `json:"daily"`
	}

	url := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%f&longitude=%f&daily=temperature_2m_max,temperature_2m_min,weather_code,precipitation_sum,precipitation_probability_max&timezone=auto&forecast_days=7",
		cityData.Latitude, cityData.Longitude)

	if err := fetchAPI(url, &data); err != nil {
		return WeatherData{}, err
	}

	if len(data.Daily.Time) == 0 {
		return WeatherData{}, fmt.Errorf("недостаточно данных для прогноза")
	}

	daily := data.Daily
	forecast := make([]DayForecast, len(daily.Time))
	for i := range daily.Time {
		if i >= len(daily.Temperature2MMax) || i >= len(daily.Temperature2MMin) {
			break
		}

		forecast[i] = DayForecast{
			Date:                     daily.Time[i],
			DayName:                  getDayName(daily.Time[i]),
			TempMax:                  int(daily.Temperature2MMax[i]),
			TempMin:                  int(daily.Temperature2MMin[i]),
			WeatherCode:              daily.WeatherCode[i],
			Description:              getWeatherDescription(daily.WeatherCode[i]),
			Precipitation:            daily.PrecipitationSum[i],
			PrecipitationProbability: daily.PrecipitationProbabilityMax[i],
			Icon:                     getWeatherIcon(daily.WeatherCode[i]),
		}
	}

	return WeatherData{
		Type:     "weekly",
		City:     cityData.Name,
		Country:  getCountryName(cityData.CountryCode),
		Forecast: forecast,
	}, nil
}

func fetchHourlyForecast(cityData *CityData, selectedDate string) (map[string]interface{}, error) {
	var data struct {
		Hourly struct {
			Time          []string  `json:"time"`
			Temperature2M []float64 `json:"temperature_2m"`
			WeatherCode   []int     `json:"weather_code"`
			Precipitation []float64 `json:"precipitation"`
		} `json:"hourly"`
		Daily struct {
			Time             []string  `json:"time"`
			WeatherCode      []int     `json:"weather_code"`
			Temperature2MMax []float64 `json:"temperature_2m_max"`
			Temperature2MMin []float64 `json:"temperature_2m_min"`
			PrecipitationSum []float64 `json:"precipitation_sum"`
		} `json:"daily"`
	}

	url := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%f&longitude=%f&hourly=temperature_2m,weather_code,precipitation&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum&timezone=auto&forecast_days=7",
		cityData.Latitude, cityData.Longitude)

	if err := fetchAPI(url, &data); err != nil {
		return nil, err
	}

	if len(data.Hourly.Time) == 0 {
		return nil, fmt.Errorf("нет почасовых данных")
	}

	targetDate, _ := time.Parse("2006-01-02", selectedDate)

	dailyForecast := make([]map[string]interface{}, 0)
	for i, dateStr := range data.Daily.Time {
		if i >= len(data.Daily.Temperature2MMax) {
			break
		}
		dailyForecast = append(dailyForecast, map[string]interface{}{
			"date":          dateStr,
			"day_name":      getDayName(dateStr),
			"temp_max":      int(data.Daily.Temperature2MMax[i]),
			"temp_min":      int(data.Daily.Temperature2MMin[i]),
			"weather_code":  data.Daily.WeatherCode[i],
			"precipitation": data.Daily.PrecipitationSum[i],
			"icon":          getWeatherIcon(data.Daily.WeatherCode[i]),
		})
	}

	// Почасовой прогноз
	hourlyForecast := make([]map[string]interface{}, 0)
	for i, hourTimeStr := range data.Hourly.Time {
		if i >= len(data.Hourly.Temperature2M) {
			break
		}

		if hourTime, err := time.Parse("2006-01-02T15:04", hourTimeStr); err == nil &&
			hourTime.Year() == targetDate.Year() && hourTime.Month() == targetDate.Month() &&
			hourTime.Day() == targetDate.Day() && hourTime.Hour()%3 == 0 {

			hourlyForecast = append(hourlyForecast, map[string]interface{}{
				"time":          fmt.Sprintf("%02d:00", hourTime.Hour()),
				"temperature":   int(data.Hourly.Temperature2M[i]),
				"weather_code":  data.Hourly.WeatherCode[i],
				"precipitation": data.Hourly.Precipitation[i],
				"icon":          getWeatherIcon(data.Hourly.WeatherCode[i]),
			})
		}
	}

	return map[string]interface{}{
		"city":            cityData.Name,
		"country":         getCountryName(cityData.CountryCode),
		"selected_date":   selectedDate,
		"daily_forecast":  dailyForecast,
		"hourly_forecast": hourlyForecast,
	}, nil
}

func fetchAPI(url string, target interface{}) error {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API вернуло статус: %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(target)
}

func getCachedWeather(cacheKey string) (*WeatherData, error) {
	if db == nil {
		return nil, fmt.Errorf("database not connected")
	}

	var weatherDataJSON string
	err := db.QueryRow(`
		SELECT weather_data 
		FROM weather_cache 
		WHERE cache_key = $1 AND expires_at > CURRENT_TIMESTAMP`,
		cacheKey).Scan(&weatherDataJSON)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var weatherData WeatherData
	return &weatherData, json.Unmarshal([]byte(weatherDataJSON), &weatherData)
}

func saveWeatherData(cityData *CityData, forecastType string, weatherData WeatherData, userIP string) {
	if db == nil {
		return
	}

	weatherDataJSON, _ := json.Marshal(weatherData)

	// Сохраняем в кэш
	db.Exec(`
		INSERT INTO weather_cache (cache_key, city_name, forecast_type, weather_data, expires_at)
		VALUES ($1, $2, $3, $4, $5) 
		ON CONFLICT (cache_key) DO UPDATE SET 
		weather_data=EXCLUDED.weather_data, expires_at=EXCLUDED.expires_at`,
		strings.ToLower(cityData.Name)+"_"+forecastType,
		cityData.Name, forecastType, weatherDataJSON,
		time.Now().Add(10*time.Minute))

	// Сохраняем запрос
	db.Exec(`
		INSERT INTO weather_requests (city_name, country_code, latitude, longitude, forecast_type, weather_data, user_ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		cityData.Name, cityData.CountryCode, cityData.Latitude, cityData.Longitude,
		forecastType, weatherDataJSON, userIP)

	// Обновляем статистику
	updateWeatherStats(cityData, weatherData)
}

func saveHourlyRequest(cityData *CityData, hourlyData map[string]interface{}, userIP string) {
	if db == nil {
		return
	}

	hourlyDataJSON, _ := json.Marshal(hourlyData)
	db.Exec(`
		INSERT INTO weather_requests (city_name, country_code, latitude, longitude, forecast_type, weather_data, user_ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		cityData.Name, cityData.CountryCode, cityData.Latitude, cityData.Longitude,
		"hourly", hourlyDataJSON, userIP)
}

func updateWeatherStats(cityData *CityData, weatherData WeatherData) {
	var weatherCode, temperature int

	if weatherData.Type == "current" {
		weatherCode = getWeatherCodeFromDescription(weatherData.Description)
		temperature = weatherData.Temperature
	} else if weatherData.Type == "weekly" && len(weatherData.Forecast) > 0 {
		weatherCode = weatherData.Forecast[0].WeatherCode
		temperature = (weatherData.Forecast[0].TempMax + weatherData.Forecast[0].TempMin) / 2
	} else {
		return
	}

	var existingID int
	err := db.QueryRow(`
		SELECT id 
		FROM weather_stats 
		WHERE city_name = $1 AND weather_code = $2`,
		cityData.Name, weatherCode).Scan(&existingID)

	switch err {
	case sql.ErrNoRows:
		db.Exec(`
			INSERT INTO weather_stats (city_name, country_code, weather_code, temperature, description) 
			VALUES ($1, $2, $3, $4, $5)`,
			cityData.Name, cityData.CountryCode, weatherCode, temperature, weatherData.Description)
	case nil:
		db.Exec(`
			UPDATE weather_stats 
			SET request_count=request_count+1, last_requested=CURRENT_TIMESTAMP, 
				temperature=$1, description=$2 
			WHERE city_name=$3 AND weather_code=$4`,
			temperature, weatherData.Description, cityData.Name, weatherCode)
	}
}

// Функции для работы с осадками и описаниями
func getPrecipitationInfo(weatherCode int, precipitation, rain, showers, snowfall float64) Precipitation {
	precipCodes := []int{51, 53, 55, 56, 57, 61, 63, 65, 66, 67, 71, 73, 75, 77, 80, 81, 82, 85, 86}
	snowCodes := []int{71, 73, 75, 77, 85, 86}
	rainCodes := []int{51, 53, 55, 56, 57, 61, 63, 65, 66, 67, 80, 81, 82}

	precipType, amount := "none", 0.0
	hasPrecip := contains(precipCodes, weatherCode)

	if snowfall > 0 || (hasPrecip && contains(snowCodes, weatherCode)) {
		precipType, amount = "snow", max(snowfall, 0.1)
	} else if rain > 0 || showers > 0 || (hasPrecip && contains(rainCodes, weatherCode)) {
		precipType, amount = "rain", max(max(rain, showers), precipitation)
		if amount == 0 && hasPrecip {
			amount = 0.1
		}
	}

	intensity, description := "none", "Без осадков"
	if amount > 0 {
		switch {
		case amount < 0.5:
			intensity, description = "light", "Небольшие осадки"
		case amount < 4.0:
			intensity, description = "moderate", "Умеренные осадки"
		default:
			intensity, description = "heavy", "Сильные осадки"
		}

		switch precipType {
		case "rain":
			switch intensity {
			case "light":
				description = "Небольшой дождь"
			case "moderate":
				description = "Дождь"
			case "heavy":
				description = "Сильный дождь"
			}
		case "snow":
			switch intensity {
			case "light":
				description = "Небольшой снег"
			case "moderate":
				description = "Снег"
			case "heavy":
				description = "Сильный снег"
			}
		}
	}

	return Precipitation{
		Type:        precipType,
		Amount:      round(amount, 1),
		Intensity:   intensity,
		Description: description,
		Rain:        round(rain, 1),
		Snow:        round(snowfall, 1),
	}
}

func getWeatherDescription(code int) string {
	descriptions := map[int]string{
		0: "Ясно", 1: "Преимущественно ясно", 2: "Переменная облачность", 3: "Пасмурно",
		45: "Туман", 48: "Туман с инеем", 51: "Легкая морось", 53: "Умеренная морось", 55: "Сильная морось",
		61: "Небольшой дождь", 63: "Умеренный дождь", 65: "Сильный дождь", 71: "Небольшой снег",
		73: "Умеренный снег", 75: "Сильный снег", 80: "Небольшой ливень", 81: "Умеренный ливень",
		82: "Сильный ливень", 85: "Небольшой снегопад", 86: "Сильный снегопад", 95: "Гроза",
		96: "Гроза с градом", 99: "Сильная гроза с градом",
	}
	if desc, exists := descriptions[code]; exists {
		return desc
	}
	return "Облачно"
}

func getWeatherIcon(code int) string {
	icons := map[int]string{
		0: "☀️", 1: "🌤️", 2: "⛅", 3: "☁️", 45: "🌫️", 48: "🌫️", 51: "🌧️", 53: "🌧️", 55: "🌧️",
		61: "🌦️", 63: "🌧️", 65: "🌧️", 71: "🌨️", 73: "🌨️", 75: "🌨️", 80: "⛈️", 81: "⛈️",
		82: "⛈️", 85: "❄️", 86: "❄️", 95: "⛈️", 96: "⛈️", 99: "⛈️",
	}
	if icon, exists := icons[code]; exists {
		return icon
	}
	return "🌤️"
}

func getCountryName(countryCode string) string {
	countries := map[string]string{
		"RU": "Россия", "UA": "Украина", "BY": "Беларусь", "KZ": "Казахстан", "US": "США",
		"GB": "Великобритания", "FR": "Франция", "DE": "Германия", "IT": "Италия", "ES": "Испания",
		"JP": "Япония", "CN": "Китай", "KR": "Корея", "CA": "Канада", "AU": "Австралия",
	}
	if name, exists := countries[countryCode]; exists {
		return name
	}
	return countryCode
}

func getDayName(dateStr string) string {
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return dateStr
	}

	today := time.Now().Truncate(24 * time.Hour)
	targetDate := date.Truncate(24 * time.Hour)

	days := map[string]string{
		"Monday": "Понедельник", "Tuesday": "Вторник", "Wednesday": "Среда",
		"Thursday": "Четверг", "Friday": "Пятница", "Saturday": "Суббота", "Sunday": "Воскресенье",
	}

	switch {
	case targetDate.Equal(today):
		return "Сегодня"
	case targetDate.Equal(today.Add(24 * time.Hour)):
		return "Завтра"
	default:
		if russianDay, exists := days[date.Format("Monday")]; exists {
			return russianDay
		}
		return date.Format("Monday")
	}
}

func getWeatherCodeFromDescription(description string) int {
	codes := map[string]int{
		"Ясно": 0, "Преимущественно ясно": 1, "Переменная облачность": 2, "Пасмурно": 3,
		"Туман": 45, "Туман с инеем": 48, "Легкая морось": 51, "Умеренная морось": 53,
		"Сильная морось": 55, "Небольшой дождь": 61, "Умеренный дождь": 63, "Сильный дождь": 65,
		"Небольшой снег": 71, "Умеренный снег": 73, "Сильный снег": 75, "Небольшой ливень": 80,
		"Умеренный ливень": 81, "Сильный ливень": 82, "Небольшой снегопад": 85, "Сильный снегопад": 86,
		"Гроза": 95, "Гроза с градом": 96, "Сильная гроза с градом": 99,
	}
	if code, exists := codes[description]; exists {
		return code
	}
	return 2
}

// Утилиты
func contains(slice []int, item int) bool {
	for _, v := range slice {
		if v == item {
			return true
		}
	}
	return false
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func round(value float64, precision int) float64 {
	ratio := 1.0
	for i := 0; i < precision; i++ {
		ratio *= 10
	}
	return float64(int(value*ratio+0.5)) / ratio
}

func getClientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return strings.Split(ip, ",")[0]
	}
	return strings.Split(r.RemoteAddr, ":")[0]
}

func jsonError(w http.ResponseWriter, message string) {
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
