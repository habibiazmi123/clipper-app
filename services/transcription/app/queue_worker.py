import os
import json
import logging
import time
import tempfile
import redis
from clipper_shared.rabbitmq import RabbitMQClient
from clipper_shared.minio_client import MinIOClient
from faster_whisper import WhisperModel
import subprocess

logger = logging.getLogger(__name__)

class TranscriptionWorker:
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
        
        # Load whisper model (use CPU for now, or CUDA if available)
        device = os.environ.get("WHISPER_DEVICE", "cpu")
        compute_type = "int8" if device == "cpu" else "float16"
        logger.info(f"Loading Whisper model on {device}...")
        self.model = WhisperModel("base", device=device, compute_type=compute_type)
        logger.info("Whisper model loaded!")

    def _extract_audio(self, video_path: str, audio_path: str):
        cmd = [
            "ffmpeg", "-i", video_path,
            "-vn", "-acodec", "pcm_s16le", "-ar", "16000", "-ac", "1",
            "-y", audio_path
        ]
        subprocess.run(cmd, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)

    def update_job_state(self, job_id, status):
        state_str = self.rdb.get(f"job:{job_id}")
        if state_str:
            state = json.loads(state_str)
            state['status'] = status
            state['updated_at'] = time.time()
            self.rdb.set(f"job:{job_id}", json.dumps(state), ex=604800)

    def process_message(self, job: dict) -> bool:
        job_id = job.get('job_id')
        video_id = job.get('video_id')
        raw_video_path = job.get('raw_video_path')

        if not all([job_id, video_id, raw_video_path]):
            logger.error("Invalid job format")
            return False

        logger.info(f"Processing transcription for job {job_id}")
        self.update_job_state(job_id, "transcribing")

        try:
            with tempfile.TemporaryDirectory() as tmpdir:
                video_local = os.path.join(tmpdir, f"video_{video_id}.mp4")
                audio_local = os.path.join(tmpdir, f"audio_{video_id}.wav")
                transcript_local = os.path.join(tmpdir, f"transcript_{video_id}.json")

                logger.info("Downloading raw video...")
                self.minio.download_file("raw", raw_video_path.replace("raw/", ""), video_local)

                logger.info("Extracting audio...")
                self._extract_audio(video_local, audio_local)

                logger.info("Transcribing with Whisper...")
                segments, info = self.model.transcribe(audio_local, word_timestamps=True)
                
                transcript_data = {
                    "video_id": video_id,
                    "language": info.language,
                    "segments": []
                }

                duration = info.duration
                for idx, segment in enumerate(segments):
                    percent = min((segment.end / duration) * 100, 100.0)
                    logger.info(f"Transcription progress: {percent:.1f}% ({segment.end:.1f}s/{duration:.1f}s)")
                    
                    words = []
                    for word in segment.words:
                        words.append({
                            "word": word.word,
                            "start": word.start,
                            "end": word.end,
                            "probability": word.probability
                        })
                    
                    transcript_data["segments"].append({
                        "id": idx,
                        "start": segment.start,
                        "end": segment.end,
                        "text": segment.text,
                        "words": words
                    })

                with open(transcript_local, 'w', encoding='utf-8') as f:
                    json.dump(transcript_data, f, ensure_ascii=False)

                logger.info("Uploading transcript to MinIO...")
                self.minio.ensure_bucket("transcripts")
                transcript_object_name = f"{video_id}.json"
                self.minio.upload_file("transcripts", transcript_object_name, transcript_local, "application/json")

                self.update_job_state(job_id, "transcribed")
                
                logger.info("Publishing to detect_hooks queue...")
                next_job = {
                    "job_id": job_id,
                    "video_id": video_id,
                    "transcript_path": f"transcripts/{transcript_object_name}",
                    "retry_count": 0
                }
                self.rmq.publish("job.detect_hooks", next_job)

            return True

        except Exception as e:
            logger.error(f"Failed to transcribe: {e}")
            self.update_job_state(job_id, "failed")
            return False

    def start(self):
        self.rmq.consume("q.transcribe", "job.transcribe", self.process_message)
