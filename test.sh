#!/usr/bin/env bash

# 配置
SERVER_URL="http://localhost:9487"
POLL_INTERVAL=1  # 輪詢間隔（秒）
MAX_RETRIES=60   # 最多重試次數

# 如果有傳入 job_id，直接查詢結果；否則先執行任務
if [ -n "$1" ]; then
    # 從 JSON 參數提取 job_id，例如: {"job_id":"xxx"}
    JOB_ID=$(echo "$1" | grep -o '"job_id":"[^"]*"' | cut -d'"' -f4)
else
    # 執行新任務
    echo "正在執行任務..."
    RESPONSE=$(curl -s -X POST "$SERVER_URL/execute" \
        -H 'Content-Type: application/json' \
        -d '{"code":"print(\"hello, world!\")"}')
    
    # 提取 job_id
    JOB_ID=$(echo "$RESPONSE" | grep -o '"job_id":"[^"]*"' | cut -d'"' -f4)
    
    if [ -z "$JOB_ID" ]; then
        echo "執行失敗，回應：$RESPONSE"
        exit 1
    fi
    
    echo "任務已提交，Job ID: $JOB_ID"
fi

# 輪詢結果
echo "開始輪詢結果..."
RETRY=0

while [ $RETRY -lt $MAX_RETRIES ]; do
    RESULT=$(curl -s "$SERVER_URL/result/$JOB_ID")
    
    # 檢查是否包含結果（簡單檢查，可根據實際回應調整）
    if echo "$RESULT" | grep -q "result\|output\|status"; then
        # 如果還在處理中，通常會有特定的狀態標記
        if echo "$RESULT" | grep "RUNNING"; then
            echo "[$RETRY/$MAX_RETRIES] 任務進行中..."
        else
            echo "Result ready: "
            echo "$RESULT" | jq '.' 2>/dev/null || echo "$RESULT"
            exit 0
        fi
    else
        echo "[$RETRY/$MAX_RETRIES] 等待中... $RESULT"
    fi
    
    RETRY=$((RETRY + 1))
    sleep $POLL_INTERVAL
done

echo "輪詢超時（$MAX_RETRIES 次）"
exit 1
