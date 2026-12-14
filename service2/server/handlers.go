package server

import (
	"context"
	"dictionary-service/models"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v4"
)

// handleTranslate обрабатывает запросы на перевод слова
func (s *Server) handleTranslate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только POST метод", http.StatusMethodNotAllowed)
		return
	}

	var req models.TranslateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		requestLogger(r.Context(), s.logger).WarnContext(r.Context(), "Ошибка декодирования запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	if req.SourceLang == "" || req.TargetLang == "" || req.Word == "" {
		s.writeError(r.Context(), w, "MISSING_PARAMS", "Поля source_lang, target_lang и word обязательны", http.StatusBadRequest)
		return
	}

	if !isValidLang(req.SourceLang) || !isValidLang(req.TargetLang) {
		s.writeError(r.Context(), w, "UNSUPPORTED_LANG", "Поддерживаются языки: ru, en, zh", http.StatusBadRequest)
		return
	}

	requestLogger(r.Context(), s.logger).InfoContext(r.Context(), "Перевод:",
		slog.String("source_lang", req.SourceLang),
		slog.String("target_lang", req.TargetLang),
		slog.String("word", req.Word),
	)

	sourceCol := langToColumn(req.SourceLang)
	targetCol := langToColumn(req.TargetLang)

	query := `SELECT ` + targetCol + ` FROM dictionary.dictionary_table WHERE LOWER(` + sourceCol + `) = LOWER($1)`

	var translation string
	err := s.queryRow(r.Context(), "translate", query, req.Word).Scan(&translation)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			requestLogger(r.Context(), s.logger).WarnContext(r.Context(), "Слово не найдено в словаре",
				slog.String("word", req.Word),
				slog.String("source_lang", req.SourceLang),
			)
			s.writeError(r.Context(), w, "WORD_NOT_FOUND", "Слово не найдено в словаре", http.StatusNotFound)
		} else {
			requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка запроса перевода",
				slog.String("word", req.Word),
				slog.Any("error", err),
			)
			s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка получения перевода", http.StatusInternalServerError)
		}
		return
	}

	requestLogger(r.Context(), s.logger).InfoContext(r.Context(), "Перевод: ",
		slog.String("word", req.Word),
		slog.String("translation", translation),
	)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(models.TranslateResponse{
		Translation: translation,
	})
}

// handleLanguages возвращает список поддерживаемых языков
func (s *Server) handleLanguages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только GET метод", http.StatusMethodNotAllowed)
		return
	}

	requestLogger(r.Context(), s.logger).DebugContext(r.Context(), "Запрос списка языков")

	response := models.LanguagesResponse{
		Languages: []models.LanguageInfo{
			{Code: "ru", Name: "Русский"},
			{Code: "en", Name: "English"},
			{Code: "zh", Name: "中文 (Chinese)"},
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}

// handleTopics возвращает список уникальных тем из БД
func (s *Server) handleTopics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только GET метод", http.StatusMethodNotAllowed)
		return
	}

	requestLogger(r.Context(), s.logger).DebugContext(r.Context(), "Запрос списка тем")

	rows, err := s.queryRows(r.Context(), "list_topics", `SELECT DISTINCT category FROM dictionary.dictionary_table ORDER BY category`)
	if err != nil {
		requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка запроса тем", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка получения тем", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var topics []string
	for rows.Next() {
		var topic string
		if err := rows.Scan(&topic); err != nil {
			requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка сканирования темы", slog.Any("error", err))
			continue
		}
		topics = append(topics, topic)
	}

	if err := rows.Err(); err != nil {
		requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка итерации тем", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка получения тем", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(models.TopicsResponse{Topics: topics})
}

// handleTopicWords возвращает слова по теме для указанных языков
func (s *Server) handleTopicWords(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только POST метод", http.StatusMethodNotAllowed)
		return
	}

	var req models.TopicWordsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		requestLogger(r.Context(), s.logger).WarnContext(r.Context(), "Ошибка декодирования запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	if req.Topic == "" || len(req.Languages) == 0 {
		s.writeError(r.Context(), w, "MISSING_PARAMS", "Поля topic и languages обязательны", http.StatusBadRequest)
		return
	}

	for _, lang := range req.Languages {
		if !isValidLang(lang) {
			s.writeError(r.Context(), w, "UNSUPPORTED_LANG", "Поддерживаются языки: ru, en, zh", http.StatusBadRequest)
			return
		}
	}

	requestLogger(r.Context(), s.logger).DebugContext(r.Context(), "Запрос слов по теме",
		slog.String("topic", req.Topic),
		slog.Any("languages", req.Languages),
	)

	cols := make([]string, len(req.Languages))
	for i, lang := range req.Languages {
		cols[i] = langToColumn(lang)
	}

	query := `SELECT ` + strings.Join(cols, ", ") +
		` FROM dictionary.dictionary_table WHERE LOWER(category) = LOWER($1) ORDER BY ` + cols[0]

	rows, err := s.queryRows(r.Context(), "topic_words", query, req.Topic)
	if err != nil {
		requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка запроса слов по теме", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка получения слов по теме", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var words []models.WordEntry
	for rows.Next() {
		vals := make([]any, len(req.Languages))
		ptrs := make([]any, len(req.Languages))
		for i := range ptrs {
			ptrs[i] = &vals[i]
		}

		if err := rows.Scan(ptrs...); err != nil {
			requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка сканирования строки", slog.Any("error", err))
			continue
		}

		translations := make(map[string]string, len(req.Languages))
		for i, lang := range req.Languages {
			if s, ok := vals[i].(string); ok {
				translations[lang] = s
			}
		}

		words = append(words, models.WordEntry{Translations: translations})
	}

	if err := rows.Err(); err != nil {
		requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка итерации слов", slog.Any("error", err))
		s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка получения слов по теме", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(models.TopicWordsResponse{
		Topic: req.Topic,
		Words: words,
	})
}

// handleCheckTranslation проверяет правильность перевода пользователя
func (s *Server) handleCheckTranslation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только POST метод", http.StatusMethodNotAllowed)
		return
	}

	var req models.CheckTranslationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		requestLogger(r.Context(), s.logger).WarnContext(r.Context(), "Ошибка декодирования запроса", slog.Any("error", err))
		s.writeError(r.Context(), w, "INVALID_JSON", "Неверный формат запроса", http.StatusBadRequest)
		return
	}

	if req.Word == "" || req.SourceLang == "" {
		s.writeError(r.Context(), w, "MISSING_PARAMS", "Поля word и source_lang обязательны", http.StatusBadRequest)
		return
	}

	if !isValidLang(req.SourceLang) {
		s.writeError(r.Context(), w, "UNSUPPORTED_LANG", "Поддерживаются языки: ru, en, zh", http.StatusBadRequest)
		return
	}

	requestLogger(r.Context(), s.logger).InfoContext(r.Context(), "Проверка перевода: payload",
		slog.String("word", req.Word),
		slog.String("user_translation", req.Translation),
		slog.String("source_lang", req.SourceLang),
	)

	sourceCol := langToColumn(req.SourceLang)

	allLangs := []string{"ru", "en", "zh"}
	var targetLangs []string
	var targetCols []string
	for _, lang := range allLangs {
		if lang != req.SourceLang {
			targetLangs = append(targetLangs, lang)
			targetCols = append(targetCols, langToColumn(lang))
		}
	}

	query := `SELECT ` + strings.Join(targetCols, ", ") +
		` FROM dictionary.dictionary_table WHERE LOWER(` + sourceCol + `) = LOWER($1)`

	strs := make([]string, len(targetLangs))
	ptrs := make([]any, len(targetLangs))
	for i := range ptrs {
		ptrs[i] = &strs[i]
	}

	err := s.queryRow(r.Context(), "check_translation", query, req.Word).Scan(ptrs...)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			requestLogger(r.Context(), s.logger).WarnContext(r.Context(), "Слово не найдено в словаре",
				slog.String("word", req.Word),
				slog.String("source_lang", req.SourceLang),
			)
			s.writeError(r.Context(), w, "WORD_NOT_FOUND", "Слово не найдено в словаре", http.StatusNotFound)
		} else {
			requestLogger(r.Context(), s.logger).ErrorContext(r.Context(), "Ошибка запроса проверки перевода",
				slog.String("word", req.Word),
				slog.Any("error", err),
			)
			s.writeError(r.Context(), w, "INTERNAL_ERROR", "Ошибка проверки перевода", http.StatusInternalServerError)
		}
		return
	}

	translations := make(map[string]string, len(targetLangs))
	for i, lang := range targetLangs {
		translations[lang] = strs[i]
	}

	correct := pickCorrectTranslation(req.Translation, translations)

	requestLogger(r.Context(), s.logger).InfoContext(r.Context(), "Проверка перевода: результат",
		slog.String("word", req.Word),
		slog.String("user_translation", req.Translation),
		slog.String("correct_translation", correct),
		slog.Any("translations", translations),
	)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(models.CheckTranslationResponse{
		Translation:  correct,
		Translations: translations,
	})
}

// pickCorrectTranslation выбирает строку правильного перевода для ответа.
func pickCorrectTranslation(userTranslation string, translations map[string]string) string {
	user := strings.TrimSpace(userTranslation)
	for _, v := range translations {
		if strings.EqualFold(strings.TrimSpace(v), user) {
			return v
		}
	}
	// Chinese pinyin is stored with tone numbers (for example, ya1zi).
	// A user may omit the number; keep the stored form as the correct answer.
	if chinese := translations["zh"]; chinese != "" && samePinyinWithoutTones(user, chinese) {
		return chinese
	}
	if lang := detectLang(user); lang != "" {
		if v, ok := translations[lang]; ok && v != "" {
			return v
		}
	}
	for _, lang := range []string{"en", "zh", "ru"} {
		if v, ok := translations[lang]; ok && v != "" {
			return v
		}
	}
	return ""
}

func samePinyinWithoutTones(user, stored string) bool {
	var normalized strings.Builder
	hasTone := false
	for _, r := range strings.TrimSpace(stored) {
		if r >= '1' && r <= '5' {
			hasTone = true
			continue
		}
		normalized.WriteRune(r)
	}
	return hasTone && strings.EqualFold(user, normalized.String())
}

// detectLang определяет язык строки по диапазонам Unicode. Возвращает "" если не распознан.
func detectLang(s string) string {
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			return "zh"
		case unicode.Is(unicode.Cyrillic, r):
			return "ru"
		case unicode.Is(unicode.Latin, r):
			return "en"
		}
	}
	return ""
}

// handleHealth проверяет состояние сервиса и соединения с БД
// GET /api/v1/health
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(r.Context(), w, "METHOD_NOT_ALLOWED", "Разрешен только GET метод", http.StatusMethodNotAllowed)
		return
	}

	requestLogger(r.Context(), s.logger).DebugContext(r.Context(), "Запрос проверки здоровья")

	if err := s.db.Ping(r.Context()); err != nil {
		requestLogger(r.Context(), s.logger).WarnContext(r.Context(), "БД недоступна", slog.Any("error", err))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(models.HealthResponse{
			Status:   "unhealthy",
			Service2: "database unavailable",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(models.HealthResponse{
		Status:   "healthy",
		Service2: "ok",
	})
}

// writeError записывает JSON-ошибку в ответ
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
		requestLogger(ctx, s.logger).ErrorContext(ctx, "Ошибка кодирования ошибки", slog.Any("error", err))
	}
}

// isValidLang проверяет, что язык поддерживается
func isValidLang(lang string) bool {
	switch lang {
	case "ru", "en", "zh":
		return true
	}
	return false
}

// langToColumn возвращает имя колонки в БД для языка
func langToColumn(lang string) string {
	switch lang {
	case "ru":
		return "russian"
	case "en":
		return "english"
	case "zh":
		return "chinese"
	}
	return ""
}
