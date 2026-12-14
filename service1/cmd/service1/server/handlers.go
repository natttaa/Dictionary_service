package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"service1/models"
)

// handleTranslate обрабатывает запросы на перевод
func (s *Server) handleTranslate(w http.ResponseWriter, r *http.Request) {
	// Проверка метода
	if r.Method != http.MethodPost {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только POST метод", http.StatusMethodNotAllowed)
		return
	}

	// Чтение тела запроса
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Ошибка чтения тела запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	// Декодирование запроса
	var req models.TranslateRequest
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Ошибка декодирования запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	// Восстановление тела запроса для пересылки в Service2
	r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

	// Валидация запроса
	if err := s.validateTranslateRequest(&req); err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Ошибка валидации запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "VALIDATION_FAILED", err.Error(), http.StatusBadRequest)
		return
	}

	requestLogger(r.Context(), s.Logger).DebugContext(r.Context(), "Запрос на перевод",
		slog.String("source_lang", req.SourceLang),
		slog.String("target_lang", req.TargetLang),
		slog.String("word", req.Word),
	)

	// Перенаправление запроса к словарному сервису
	resp, err := s.forwardToDictionary(r)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка при обращении к словарному сервису", slog.Any("error", err))
		s.writeError(r.Context(), w, "SERVICE_UNAVAILABLE", "Словарный сервис недоступен", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Чтение тела ответа
	respBodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка чтения ответа от словарного сервиса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка чтения ответа", http.StatusInternalServerError)
		return
	}

	// Логируем ошибку от второго сервиса если есть
	if resp.StatusCode >= 400 {
		var errorResp models.TranslateResponse
		if err := json.Unmarshal(respBodyBytes, &errorResp); err == nil && errorResp.Error != nil {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("error_code", errorResp.Error.Code),
				slog.String("error_message", errorResp.Error.Message),
			)
		} else {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("response", string(respBodyBytes)),
			)
		}
	}

	// Копирование заголовков ответа
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}

	w.WriteHeader(resp.StatusCode)

	// Запись тела ответа
	if _, err := w.Write(respBodyBytes); err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка записи ответа", slog.Any("error", err))
	}
}

// handleLanguages обрабатывает запросы на получение списка языков
func (s *Server) handleLanguages(w http.ResponseWriter, r *http.Request) {
	// Проверка метода
	if r.Method != http.MethodGet {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только GET метод", http.StatusMethodNotAllowed)
		return
	}

	requestLogger(r.Context(), s.Logger).DebugContext(r.Context(), "Запрос списка языков")

	// Попытка получить данные от словарного сервиса
	resp, err := s.forwardToDictionary(r)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка при обращении к словарному сервису", slog.Any("error", err))
		s.writeError(r.Context(), w, "SERVICE_UNAVAILABLE", "Словарный сервис недоступен", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Чтение тела ответа
	respBodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка чтения ответа от словарного сервиса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка чтения ответа", http.StatusInternalServerError)
		return
	}

	// Логируем ошибку от второго сервиса если есть
	if resp.StatusCode >= 400 {
		var errorResp models.LanguagesResponse
		if err := json.Unmarshal(respBodyBytes, &errorResp); err == nil && errorResp.Error != nil {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("error_code", errorResp.Error.Code),
				slog.String("error_message", errorResp.Error.Message),
			)
		} else {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("response", string(respBodyBytes)),
			)
		}
	}

	// Перенаправление ответа от словарного сервиса
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	if _, err := w.Write(respBodyBytes); err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка копирования ответа", slog.Any("error", err))
	}
}

// handleTopics обрабатывает запросы на получение списка тем
func (s *Server) handleTopics(w http.ResponseWriter, r *http.Request) {
	// Проверка метода
	if r.Method != http.MethodGet {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только GET метод", http.StatusMethodNotAllowed)
		return
	}

	requestLogger(r.Context(), s.Logger).DebugContext(r.Context(), "Запрос списка тем")

	// Попытка получить данные от словарного сервиса
	resp, err := s.forwardToDictionary(r)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка при обращении к словарному сервису", slog.Any("error", err))
		s.writeError(r.Context(), w, "SERVICE_UNAVAILABLE", "Словарный сервис недоступен", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Чтение тела ответа
	respBodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка чтения ответа от словарного сервиса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка чтения ответа", http.StatusInternalServerError)
		return
	}

	// Логируем ошибку от второго сервиса если есть
	if resp.StatusCode >= 400 {
		var errorResp models.TopicsResponse
		if err := json.Unmarshal(respBodyBytes, &errorResp); err == nil && errorResp.Error != nil {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("error_code", errorResp.Error.Code),
				slog.String("error_message", errorResp.Error.Message),
			)
		} else {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("response", string(respBodyBytes)),
			)
		}
	}

	// Перенаправление ответа от словарного сервиса
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	if _, err := w.Write(respBodyBytes); err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка копирования ответа", slog.Any("error", err))
	}
}

// handleHealth обрабатывает запросы проверки здоровья
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	// Проверка метода
	if r.Method != http.MethodGet {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только GET метод", http.StatusMethodNotAllowed)
		return
	}

	requestLogger(r.Context(), s.Logger).DebugContext(r.Context(), "Запрос проверки здоровья")

	// Проверка доступности словарного сервиса
	resp, err := s.forwardToDictionary(r)
	if err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Проверка здоровья не удалась: словарный сервис недоступен", slog.Any("error", err))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		response := models.HealthResponse{
			Status:   "unhealthy",
			Service2: "unavailable",
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка кодирования ответа", slog.Any("error", err))
		}
		return
	}
	defer resp.Body.Close()

	// Чтение тела ответа
	respBodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка чтения ответа от словарного сервиса", slog.Any("error", err))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	// Логируем ошибку от второго сервиса если есть
	if resp.StatusCode >= 400 {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку при проверке здоровья",
			slog.Int("status_code", resp.StatusCode),
			slog.String("response", string(respBodyBytes)),
		)
	}

	// Декодирование ответа от словарного сервиса
	var dictHealth models.HealthResponse
	if err := json.Unmarshal(respBodyBytes, &dictHealth); err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка декодирования ответа словарного сервиса", slog.Any("error", err))
		dictHealth.Status = "unknown"
	}

	// Формирование ответа
	status := http.StatusOK
	health := "healthy"
	if resp.StatusCode != http.StatusOK || dictHealth.Status != "healthy" {
		status = http.StatusServiceUnavailable
		health = "unhealthy"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	response := models.HealthResponse{
		Status:   health,
		Service2: dictHealth.Status,
	}
	if err := json.NewEncoder(w).Encode(response); err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка кодирования ответа", slog.Any("error", err))
	}
}

// handleTopicWords обрабатывает запросы на получение слов по теме
func (s *Server) handleTopicWords(w http.ResponseWriter, r *http.Request) {
	// Проверка метода
	if r.Method != http.MethodPost {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только POST метод", http.StatusMethodNotAllowed)
		return
	}

	// Чтение тела запроса
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Ошибка чтения тела запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	// Декодирование запроса
	var req models.TopicWordsRequest
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Ошибка декодирования запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	// Восстановление тела запроса для пересылки
	r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

	requestLogger(r.Context(), s.Logger).DebugContext(r.Context(), "Запрос слов по теме",
		slog.String("topic", req.Topic),
		slog.Any("languages", req.Languages),
	)

	// Перенаправление запроса к словарному сервису
	resp, err := s.forwardToDictionary(r)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка при обращении к словарному сервису", slog.Any("error", err))
		s.writeError(r.Context(), w, "SERVICE_UNAVAILABLE", "Словарный сервис недоступен", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Чтение тела ответа
	respBodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка чтения ответа от словарного сервиса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка чтения ответа", http.StatusInternalServerError)
		return
	}

	// Логируем ошибку от второго сервиса если есть
	if resp.StatusCode >= 400 {
		var errorResp models.TopicWordsResponse
		if err := json.Unmarshal(respBodyBytes, &errorResp); err == nil && errorResp.Error != nil {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("error_code", errorResp.Error.Code),
				slog.String("error_message", errorResp.Error.Message),
			)
		} else {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("response", string(respBodyBytes)),
			)
		}
	}

	// Копирование заголовков и ответа
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if _, err := w.Write(respBodyBytes); err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка копирования ответа", slog.Any("error", err))
	}
}

// handleCheckTranslation обрабатывает запросы на проверку перевода
func (s *Server) handleCheckTranslation(w http.ResponseWriter, r *http.Request) {
	// Проверка метода
	if r.Method != http.MethodPost {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только POST метод", http.StatusMethodNotAllowed)
		return
	}

	// Чтение тела запроса
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Ошибка чтения тела запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	// Декодирование запроса
	var req models.CheckTranslationRequest
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Ошибка декодирования запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	// Восстановление тела запроса для пересылки
	r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

	requestLogger(r.Context(), s.Logger).DebugContext(r.Context(), "Запрос на проверку перевода",
		slog.String("word", req.Word),
		slog.String("translation", req.Translation),
		slog.String("source_lang", req.SourceLang),
	)

	// Перенаправление запроса к словарному сервису
	resp, err := s.forwardToDictionary(r)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка при обращении к словарному сервису", slog.Any("error", err))
		s.writeError(r.Context(), w, "SERVICE_UNAVAILABLE", "Словарный сервис недоступен", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Чтение тела ответа
	respBodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка чтения ответа от словарного сервиса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка чтения ответа", http.StatusInternalServerError)
		return
	}

	// Логируем ошибку от второго сервиса если есть
	if resp.StatusCode >= 400 {
		var errorResp models.CheckTranslationResponse
		if err := json.Unmarshal(respBodyBytes, &errorResp); err == nil && errorResp.Error != nil {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("error_code", errorResp.Error.Code),
				slog.String("error_message", errorResp.Error.Message),
			)
		} else {
			requestLogger(r.Context(), s.Logger).WarnContext(r.Context(), "Словарный сервис вернул ошибку",
				slog.Int("status_code", resp.StatusCode),
				slog.String("response", string(respBodyBytes)),
			)
		}
	}

	// Копирование заголовков и ответа
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if _, err := w.Write(respBodyBytes); err != nil {
		requestLogger(r.Context(), s.Logger).ErrorContext(r.Context(), "Ошибка копирования ответа", slog.Any("error", err))
	}
}

// forwardToDictionary перенаправляет запрос к словарному сервису
func (s *Server) forwardToDictionary(r *http.Request) (*http.Response, error) {
	url := fmt.Sprintf("%s%s", s.config.DictionaryServiceURL, r.URL.Path)

	// Чтение тела оригинального запроса
	var bodyBytes []byte
	if r.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(r.Body)
		if err != nil {
			return nil, fmt.Errorf("не удалось прочитать тело запроса: %w", err)
		}
	}

	// Создание нового запроса с тем же телом
	req, err := http.NewRequestWithContext(r.Context(), r.Method, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("не удалось создать запрос: %w", err)
	}

	// Копирование заголовков
	req.Header = r.Header.Clone()

	// Выполнение запроса
	return s.httpClient.Do(req)
}

// validateTranslateRequest валидирует запрос на перевод
func (s *Server) validateTranslateRequest(req *models.TranslateRequest) error {
	// Проверка обязательных полей
	if req.Word == "" {
		return fmt.Errorf("слово не может быть пустым")
	}
	if req.SourceLang == "" {
		return fmt.Errorf("исходный язык не может быть пустым")
	}
	if req.TargetLang == "" {
		return fmt.Errorf("целевой язык не может быть пустым")
	}

	// Проверка поддерживаемых языков
	supportedLangs := map[string]bool{"zh": true, "ru": true, "en": true}
	if !supportedLangs[req.SourceLang] {
		return fmt.Errorf("неподдерживаемый исходный язык: %s", req.SourceLang)
	}
	if !supportedLangs[req.TargetLang] {
		return fmt.Errorf("неподдерживаемый целевой язык: %s", req.TargetLang)
	}

	return nil
}

// writeError записывает ошибку в ответ
func (s *Server) writeError(ctx context.Context, w http.ResponseWriter, code, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	response := models.TranslateResponse{
		Error: &models.Error{
			Code:    code,
			Message: message,
		},
	}

	if err := json.NewEncoder(w).Encode(response); err != nil {
		requestLogger(ctx, s.Logger).ErrorContext(ctx, "Ошибка кодирования ошибки", slog.Any("error", err))
	}
}
