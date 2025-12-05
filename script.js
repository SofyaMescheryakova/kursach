// ЗАМЕНИТЕ ВСЁ СОДЕРЖИМОЕ вашего script.js на этот код:

class WeatherApp {
    constructor() {
        this.form = document.getElementById('weatherForm');
        this.cityInput = document.getElementById('cityInput');
        this.submitBtn = document.getElementById('submitBtn');
        this.loading = document.getElementById('loading');
        this.weatherResult = document.getElementById('weatherResult');
        this.error = document.getElementById('error');
        this.historySection = document.getElementById('historySection');
        this.historyList = document.getElementById('historyList');
        this.statsSection = document.getElementById('statsSection');
        this.statsContent = document.getElementById('statsContent');
        this.forecastType = 'current';
        
        this.init();
    }
    
    init() {
        this.bindEvents();
        this.cityInput.focus();
        
        // Загружаем историю и статистику при старте
        this.loadHistory();
        this.loadStats();
    }
    
    bindEvents() {
        this.form.addEventListener('submit', (e) => this.handleSubmit(e));
        
        // Переключатель прогноза (ваш код)
        document.querySelectorAll('.toggle-btn').forEach(btn => {
            btn.addEventListener('click', () => {
                document.querySelectorAll('.toggle-btn').forEach(b => b.classList.remove('active'));
                btn.classList.add('active');
                this.forecastType = btn.dataset.type;
                
                if (this.cityInput.value.trim()) {
                    this.handleSubmit(new Event('submit'));
                }
            });
        });
        
        // Быстрый выбор городов (ваш код)
        document.querySelectorAll('.suggestion').forEach(suggestion => {
            suggestion.addEventListener('click', () => {
                this.cityInput.value = suggestion.dataset.city;
                this.handleSubmit(new Event('submit'));
            });
        });
        
        // Ссылки в футере
        document.getElementById('showHistory').addEventListener('click', (e) => {
            e.preventDefault();
            this.showHistorySection();
        });
        
        document.getElementById('showStats').addEventListener('click', (e) => {
            e.preventDefault();
            this.showStatsSection();
        });
        
        // Сброс ошибок при вводе (ваш код)
        this.cityInput.addEventListener('input', () => {
            this.hideError();
            this.hideWeather();
        });
    }
    
    showHistorySection() {
        this.hideAllSections();
        this.historySection.classList.remove('hidden');
        this.loadHistory();
    }
    
    showStatsSection() {
        this.hideAllSections();
        this.statsSection.classList.remove('hidden');
        this.loadStats();
    }
    
    hideAllSections() {
        this.weatherResult.classList.add('hidden');
        this.historySection.classList.add('hidden');
        this.statsSection.classList.add('hidden');
        this.error.classList.add('hidden');
    }
    
    async handleSubmit(e) {
        e.preventDefault();
        
        const city = this.cityInput.value.trim();
        if (!city) {
            this.showError('Введите название города');
            this.cityInput.focus();
            return;
        }
        
        this.setLoading(true);
        this.hideAllSections();
        
        try {
            const weatherData = await this.fetchWeather(city, this.forecastType);
            this.showWeather(weatherData);
            // Обновляем историю после успешного запроса
            this.loadHistory();
            this.loadStats();
        } catch (error) {
            this.showError(this.getErrorMessage(error));
        } finally {
            this.setLoading(false);
        }
    }
    
    async fetchWeather(city, forecastType = 'current') {
        const response = await fetch(`/api/weather?city=${encodeURIComponent(city)}&type=${forecastType}`);
        
        if (!response.ok) {
            const errorData = await response.json();
            throw new Error(errorData.error || 'Ошибка сервера');
        }
        
        return await response.json();
    }
    
    async loadHistory() {
        try {
            const response = await fetch('/api/history?limit=5');
            const data = await response.json();
            if (data.history) {
                this.showHistory(data.history);
            }
        } catch (error) {
            console.error('Ошибка загрузки истории:', error);
        }
    }
    
    async loadStats() {
        try {
            const response = await fetch('/api/stats');
            const stats = await response.json();
            this.showStats(stats);
        } catch (error) {
            console.error('Ошибка загрузки статистики:', error);
        }
    }
    
    showHistory(history) {
        if (!history || history.length === 0) {
            this.historyList.innerHTML = '<p style="color: var(--text-light); text-align: center; padding: 20px;">История поиска пуста</p>';
            return;
        }
        
        this.historyList.innerHTML = history.map(item => `
            <div class="history-item" onclick="weatherApp.selectHistoryItem('${item.city || item.city_name}')">
                <span>${item.city || item.city_name}, ${item.country || item.country_code}</span>
                <span>${item.temperature || item.temp || '—'}°C</span>
                <small>${new Date(item.created_at).toLocaleDateString('ru-RU')}</small>
            </div>
        `).join('');
    }
    
    showStats(stats) {
        let statsHTML = '';
        
        if (stats.total_requests !== undefined) {
            statsHTML += `
                <div class="stat-item">
                    <div class="stat-value">${stats.total_requests}</div>
                    <div class="stat-label">Всего запросов</div>
                </div>
            `;
        }
        
        if (stats.unique_cities !== undefined) {
            statsHTML += `
                <div class="stat-item">
                    <div class="stat-value">${stats.unique_cities}</div>
                    <div class="stat-label">Уникальных городов</div>
                </div>
            `;
        }
        
        if (stats.popular_cities && stats.popular_cities.length > 0) {
            const topCity = stats.popular_cities[0];
            statsHTML += `
                <div class="stat-item">
                    <div class="stat-value">${topCity.city || topCity.city_name}</div>
                    <div class="stat-label">Самый популярный<br><small>${topCity.count || topCity.request_count} запросов</small></div>
                </div>
            `;
        }
        
        if (stats.last_request) {
            statsHTML += `
                <div class="stat-item">
                    <div class="stat-value">${stats.last_request.city || '—'}</div>
                    <div class="stat-label">Последний поиск<br><small>${stats.last_request.timestamp}</small></div>
                </div>
            `;
        }
        
        this.statsContent.innerHTML = statsHTML || '<p style="color: var(--text-light); text-align: center;">Статистика недоступна</p>';
    }
    
    selectHistoryItem(city) {
        this.cityInput.value = city;
        this.handleSubmit(new Event('submit'));
    }
    
    showWeather(data) {
        this.hideAllSections();
        this.weatherResult.classList.remove('hidden');
        
        if (data.type === 'weekly') {
            this.showWeeklyForecast(data);
        } else {
            this.showCurrentWeather(data);
        }
    }
    
    showCurrentWeather(data) {
        this.weatherResult.innerHTML = `
            <div class="weather-card">
                <div class="weather-header">
                    <div class="weather-city">${data.city}, ${data.country}</div>
                    <div class="weather-icon">${data.icon}</div>
                </div>
                <div class="weather-main">
                    <div class="weather-temp">${data.temperature}°C</div>
                    <div class="weather-desc">${data.description}</div>
                    <div class="weather-feels-like">Ощущается как ${data.feels_like}°C</div>
                </div>
                <div class="weather-details">
                    <div class="weather-detail">
                        <div class="detail-value">${data.humidity}%</div>
                        <div class="detail-label">💧 Влажность</div>
                    </div>
                    <div class="weather-detail">
                        <div class="detail-value">${data.pressure}</div>
                        <div class="detail-label">🌬️ Давление</div>
                    </div>
                    <div class="weather-detail">
                        <div class="detail-value">${data.wind_speed}</div>
                        <div class="detail-label">💨 Ветер м/с</div>
                    </div>
                    <div class="weather-detail precip-detail">
                        <div class="detail-value">${this.getPrecipitationIcon(data.precipitation)}</div>
                        <div class="detail-label">${this.getPrecipitationText(data.precipitation)}</div>
                    </div>
                </div>
            </div>
        `;
    }
    
    showWeeklyForecast(data) {
        this.weatherResult.innerHTML = `
            <div class="weather-card">
                <div class="weather-header">
                    <div class="weather-city">${data.city}, ${data.country}</div>
                    <div class="weather-icon">📅</div>
                </div>
                <div class="weekly-forecast">
                    ${data.forecast.map(day => `
                        <div class="forecast-day">
                            <div class="day-info">
                                <div class="day-icon">${day.icon}</div>
                                <div>
                                    <div class="day-name">${day.day_name}</div>
                                    <div class="day-date">${day.date}</div>
                                </div>
                            </div>
                            <div class="day-temps">
                                <div>
                                    <span class="day-temp-max">${day.temp_max}°</span>
                                    <span class="day-temp-min">${day.temp_min}°</span>
                                </div>
                                <div class="day-precip">
                                    ${day.precipitation > 0 ? `💧 ${day.precipitation}mm` : 'Без осадков'}
                                    ${day.precipitation_probability ? ` (${day.precipitation_probability}%)` : ''}
                                </div>
                            </div>
                        </div>
                    `).join('')}
                </div>
            </div>
        `;
    }
    
    getPrecipitationIcon(precip) {
        if (!precip) return '☀️';
        if (precip.type === 'rain') return '🌧️';
        if (precip.type === 'snow') return '❄️';
        return '☀️';
    }
    
    getPrecipitationText(precip) {
        if (!precip || precip.type === 'none') return 'Без осадков';
        return `${precip.description}: ${precip.amount}${precip.type === 'snow' ? 'см' : 'мм'}`;
    }
    
    showError(message) {
        this.error.innerHTML = `<div class="error-message">❌ ${message}</div>`;
        this.error.classList.remove('hidden');
    }
    
    hideError() {
        this.error.classList.add('hidden');
    }
    
    hideWeather() {
        this.weatherResult.classList.add('hidden');
    }
    
    setLoading(isLoading) {
        if (isLoading) {
            this.submitBtn.disabled = true;
            this.loading.classList.remove('hidden');
        } else {
            this.submitBtn.disabled = false;
            this.loading.classList.add('hidden');
        }
    }
    
    getErrorMessage(error) {
        if (error.message.includes('не найден')) {
            return error.message;
        }
        
        if (error.message.includes('Ошибка сервера')) {
            return 'Временная ошибка сервера. Попробуйте через минуту.';
        }
        
        return 'Проверьте подключение к интернету и попробуйте снова.';
    }
}

// Глобальная переменная для доступа из HTML
const weatherApp = new WeatherApp();