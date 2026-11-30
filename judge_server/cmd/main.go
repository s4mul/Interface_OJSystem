package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"judge_server/internal/model"
	"judge_server/internal/queue"
	"judge_server/internal/worker"

	"github.com/joho/godotenv"
)

func main() {
	fmt.Println("OJ Worker starting")

	if err := godotenv.Load(); err != nil {
		log.Println(".env file not found, using system environment variables")
	}

	root := os.Getenv("OJ_ROOT")
	if root == "" {
		log.Fatal("OJ_ROOT is not set")
	}

	backendURL := strings.TrimRight(
		os.Getenv("BACKEND_URL"),
		"/",
	)

	if backendURL == "" {
		log.Fatal("BACKEND_URL is not set")
	}
	callbackToken := os.Getenv("JUDGE_CALLBACK_TOKEN")
	if callbackToken == "" {
		log.Fatal("JUDGE_CALLBACK_TOKEN is not set")
	}

	reportURL := backendURL + "/api/result"
	// 감독 실행기 설정 오류는 제출을 받은 뒤 JE로 만들지 않고 시작 시 알린다.
	supervisorPath, err := resolveSupervisorPath(os.Getenv("OJ_SUPERVISOR_PATH"))
	if err != nil {
		log.Fatal(err)
	}
	q := queue.New(100)
	w := worker.New(
		root,
		reportURL,
		callbackToken,
		q,
		supervisorPath,
	)
	go func() {
		if err := w.Run(); err != nil {
			log.Fatalf(
				"worker stopped with err: %v",
				err,
			)
		}
	}()
	http.HandleFunc("/api/submissions", func(
		res http.ResponseWriter,
		req *http.Request,
	) {
		if req.Method != http.MethodPost {
			http.Error(
				res,
				"method not allowed",
				http.StatusMethodNotAllowed,
			)
			return
		}

		if req.Header.Get("Authorization") != "Bearer "+callbackToken {
			http.Error(res, "unauthorized", http.StatusUnauthorized)
			return
		}

		var job model.Job

		if err := json.NewDecoder(req.Body).Decode(&job); err != nil {
			http.Error(
				res,
				"invalid request body",
				http.StatusBadRequest,
			)
			return
		}

		q.Push(job)

		res.WriteHeader(http.StatusAccepted)
	})

	fmt.Println("Judge server running on http://localhost:8080")

	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal(err)
	}
	fmt.Println("OJ Worker stopped")
}
