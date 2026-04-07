import os
import json
import logging
import time
import tempfile
import redis
import uuid
from clipper_shared.rabbitmq import RabbitMQClient
from clipper_shared.minio_client import MinIOClient

logger = logging.getLogger(__name__)

# Basic heuristic keywords that indicate a change in tone or an important point
HOOK_KEYWORDS = ["important", "remember", "the truth is", "listen", "crazy", "secret", "never", "always"]

class HookDetectionWorker:
    def __init__(self):
        rabbit_url = os.environ.get("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/")
        minio_endpoint = os.environ.get("MINIO_ENDPOINT", "localhost:9000")
        minio_access = os.environ.get("MINIO_ACCESS_KEY", "minioadmin")
        minio_secret = os.environ.get("MINIO_SECRET_KEY", "minioadmin123")
        redis_addr = os.environ.get("REDIS_ADDR", "localhost")
        redis_port = int(os.environ.get("REDIS_PORT", "6379"))

        self.rmq = RabbitMQClient(rabbit_url)
        self.minio = MinIOClient(minio_endpoint, minio_access, minio_secret, secure=False)
        self.rdb = redis.Redis(host=redis_addr, port=redis_port, decode_responses=True)

    def update_job_state(self, job_id, status):
        state_str = self.rdb.get(f"job:{job_id}")
        if state_str:
            state = json.loads(state_str)
            state['status'] = status
            state['updated_at'] = time.time()
            self.rdb.set(f"job:{job_id}", json.dumps(state), ex=604800)
            
    def add_clip_to_job(self, job_id, clip_id):
        # Optional: track created clip IDs in redis
        self.rdb.sadd(f"job:{job_id}:clips", clip_id)

    def score_segments(self, segments):
        # A very basic algorithm: group 30-second chunks and score them based on keywords
        hooks = []
        chunk_duration = 30.0 # Target 30s clips
        
        current_chunk = []
        current_start = -1
        
        for seg in segments:
            if current_start == -1:
                current_start = seg['start']
                
            current_chunk.append(seg)
            
            if seg['end'] - current_start >= chunk_duration:
                # Score this chunk
                text = " ".join([s['text'] for s in current_chunk]).lower()
                score = 0.5 # base score
                for kw in HOOK_KEYWORDS:
                    if kw in text:
                        score += 0.1
                score = min(score, 1.0)
                
                if score >= 0.6: # threshold for a "hook"
                    clip_id = str(uuid.uuid4())
                    hooks.append({
                        "clip_id": clip_id,
                        "start_time": current_start,
                        "end_time": seg['end'],
                        "score": score,
                        "reason": "heuristic_score_high",
                        "transcript_segment_ids": [s['id'] for s in current_chunk]
                    })
                    
                current_chunk = []
                current_start = -1
                
        # If we didn't find any hooks, just return the first 30 seconds as fallback
        if not hooks and segments:
            clip_id = str(uuid.uuid4())
            hooks.append({
                "clip_id": clip_id,
                "start_time": segments[0]['start'],
                "end_time": min(segments[-1]['end'], segments[0]['start'] + 30.0),
                "score": 0.5,
                "reason": "fallback_first_segment",
                "transcript_segment_ids": []
            })
            
        # Top 3 hooks only
        hooks.sort(key=lambda x: x['score'], reverse=True)
        return hooks[:3]

    def process_message(self, job: dict) -> bool:
        job_id = job.get('job_id')
        video_id = job.get('video_id')
        transcript_path = job.get('transcript_path')

        if not all([job_id, video_id, transcript_path]):
            logger.error("Invalid job format")
            return False

        logger.info(f"Processing hook detection for job {job_id}")
        self.update_job_state(job_id, "detecting_hooks")

        try:
            with tempfile.TemporaryDirectory() as tmpdir:
                local_tr = os.path.join(tmpdir, "transcript.json")
                self.minio.download_file("transcripts", transcript_path.replace("transcripts/", ""), local_tr)
                
                with open(local_tr, 'r') as f:
                    transcript_data = json.load(f)
                    
                hooks = self.score_segments(transcript_data['segments'])
                
                logger.info(f"Found {len(hooks)} hooks. Publishing clip jobs...")
                
                for hook in hooks:
                    self.add_clip_to_job(job_id, hook['clip_id'])
                    
                    clip_job = {
                        "job_id": job_id,
                        "video_id": video_id,
                        "clip_id": hook['clip_id'],
                        "start_time": hook['start_time'],
                        "end_time": hook['end_time'],
                        "raw_video_path": f"raw/{video_id}.mp4",
                        "transcript_path": transcript_path,
                        "hook_score": hook['score'],
                        "retry_count": 0
                    }
                    self.rmq.publish("job.clip", clip_job)

                self.update_job_state(job_id, "hooks_detected")
            return True

        except Exception as e:
            logger.error(f"Failed to detect hooks: {e}")
            self.update_job_state(job_id, "failed")
            return False

    def start(self):
        self.rmq.consume("q.detect_hooks", "job.detect_hooks", self.process_message)
