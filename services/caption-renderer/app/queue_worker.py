import os
import json
import logging
import time
import tempfile
import redis
from clipper_shared.rabbitmq import RabbitMQClient
from clipper_shared.minio_client import MinIOClient

logger = logging.getLogger(__name__)

class CaptionRendererWorker:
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

    def generate_ass(self, transcript_data, clip_id, output_path, clip_start, clip_end):
        # Basic ASS Styling for TikTok style
        # Yellow highlighted text for current word, white for others.
        
        ass_header = """[Script Info]
ScriptType: v4.00+
PlayResX: 608
PlayResY: 1080

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,36,&H0000FFFF,&H000000FF,&H00000000,&H80000000,-1,0,0,0,100,100,0,0,1,2,2,5,10,10,250,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
"""
        
        def format_time(seconds):
            # ASS Format: h:mm:ss.cs (centiseconds)
            seconds = max(0, seconds)
            h = int(seconds / 3600)
            m = int((seconds % 3600) / 60)
            s = int(seconds % 60)
            cs = int((seconds % 1) * 100)
            return f"{h}:{m:02d}:{s:02d}.{cs:02d}"

        with open(output_path, 'w', encoding='utf-8') as f:
            f.write(ass_header)
            
            for segment in transcript_data['segments']:
                if not segment['words']:
                    continue
                    
                for idx, word in enumerate(segment['words']):
                    w_start_raw = word['start']
                    w_end_raw = word['end']
                    
                    if w_end_raw < clip_start or w_start_raw > clip_end:
                        continue
                        
                    w_start = format_time(w_start_raw - clip_start)
                    w_end = format_time(w_end_raw - clip_start)
                    
                    # Highlight color (Yellow: &H0000FFFF)
                    text_parts = []
                    for w_idx, w in enumerate(segment['words']):
                        # Only show words that fall in the clip
                        if w['end'] < clip_start or w['start'] > clip_end:
                            continue
                            
                        clean_word = w['word'].strip()
                        if w_idx == idx:
                            text_parts.append(rf"{{\c&H00FFFF&}}{clean_word}{{\c&HFFFFFF&}}")
                        else:
                            text_parts.append(clean_word)
                            
                    full_text = " ".join(text_parts)
                    
                    dialogue = f"Dialogue: 0,{w_start},{w_end},Default,,0,0,0,,{full_text}\n"
                    f.write(dialogue)

    def process_message(self, job: dict) -> bool:
        job_id = job.get('job_id')
        clip_id = job.get('clip_id')
        transcript_path = job.get('transcript_path')
        processed_video_path = job.get('processed_video_path')
        start_time = job.get('start_time', 0.0)
        end_time = job.get('end_time', 0.0)

        if not all([job_id, clip_id, transcript_path]):
            logger.error("Invalid caption render job format")
            return False

        logger.info(f"Processing caption generation for clip {clip_id}")
        self.update_job_state(job_id, "rendering_captions")

        try:
            with tempfile.TemporaryDirectory() as tmpdir:
                local_tr = os.path.join(tmpdir, "transcript.json")
                local_ass = os.path.join(tmpdir, "captions.ass")
                
                logger.info("Downloading transcript...")
                self.minio.download_file("transcripts", transcript_path.replace("transcripts/", ""), local_tr)
                
                with open(local_tr, 'r') as f:
                    transcript_data = json.load(f)
                    
                logger.info("Generating ASS file...")
                self.generate_ass(transcript_data, clip_id, local_ass, start_time, end_time)
                
                logger.info("Uploading ASS file...")
                self.minio.ensure_bucket("captions")
                ass_object_name = f"{clip_id}.ass"
                self.minio.upload_file("captions", ass_object_name, local_ass, "text/plain")
                
                # Publish to Final Render
                next_job = {
                    "job_id": job_id,
                    "clip_id": clip_id,
                    "processed_video_path": processed_video_path,
                    "caption_path": f"captions/{ass_object_name}",
                    "output_path": f"final/{clip_id}_final.mp4",
                    "start_time": start_time,
                    "end_time": end_time,
                    "retry_count": 0
                }
                
                self.rmq.publish("job.final_render", next_job)
                
            return True

        except Exception as e:
            logger.error(f"Failed to generate captions: {e}")
            self.update_job_state(job_id, "failed")
            return False

    def start(self):
        self.rmq.consume("q.render_captions", "job.render_captions", self.process_message)
