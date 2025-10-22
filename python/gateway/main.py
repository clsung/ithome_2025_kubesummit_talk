from fastapi import FastAPI
from pydantic import BaseModel
import uuid, redis, json, os

REDIS_URL = os.environ.get("REDIS_URL", "redis://localhost:6379/0")
rdb = redis.Redis.from_url(REDIS_URL, decode_responses=True)


class ExecRequest(BaseModel):
    code: str
    stdin: str | None = None


app = FastAPI(title="Python Code Runner API")


@app.post("/execute")
async def execute(req: ExecRequest):
    job_id = str(uuid.uuid4())
    rdb.hset(job_id, mapping={"status": "PENDING"})
    rdb.rpush("job_queue", json.dumps(req.model_dump() | {"job_id": job_id}))
    return {"job_id": job_id}


@app.get("/result/{job_id}")
async def result(job_id: str):
    data = rdb.hgetall(job_id)
    if not data:
        return {"error": "job_id not found"}
    return data
