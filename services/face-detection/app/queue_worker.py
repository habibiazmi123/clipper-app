import os
import json
import logging
import time
import tempfile
import redis
import cv2
import mediapipe as mp
from clipper_shared.rabbitmq import RabbitMQClient
from clipper_shared.minio_client import MinIOClient

logger = logging.getLogger(__name__)

class FaceDetectionWorker:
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
        
        self.mp_face_detection = mp.solutions.face_detection
        logger.info("MediaPipe initialized")

    def update_job_state(self, job_id, status):
        state_str = self.rdb.get(f"job:{job_id}")
        if state_str:
            state = json.loads(state_str)
            state['status'] = status
            state['updated_at'] = time.time()
            self.rdb.set(f"job:{job_id}", json.dumps(state), ex=604800)

    def detect_faces(self, video_path):
        cap = cv2.VideoCapture(video_path)
        fps = cap.get(cv2.CAP_PROP_FPS)
        width = int(cap.get(cv2.CAP_PROP_FRAME_WIDTH))
        height = int(cap.get(cv2.CAP_PROP_FRAME_HEIGHT))
        
        face_data = []
        frame_idx = 0
        
        # To avoid jumping crop, we can track the 'moving average' of the face center
        prev_center_x = width // 2
        
        with self.mp_face_detection.FaceDetection(model_selection=1, min_detection_confidence=0.5) as face_detector:
            while cap.isOpened():
                success, image = cap.read()
                if not success:
                    break
                    
                # Evaluate once per 5 frames to save process time (Optional but speeds up significantly)
                if frame_idx % 3 == 0:
                    image_rgb = cv2.cvtColor(image, cv2.COLOR_BGR2RGB)
                    results = face_detector.process(image_rgb)
                    
                    target_x = prev_center_x
                    found_face = False
                    
                    if results.detections:
                        # Find the largest face
                        best_det = None
                        best_area = 0
                        for det in results.detections:
                            bbox = det.location_data.relative_bounding_box
                            area = bbox.width * bbox.height
                            if area > best_area:
                                best_area = area
                                best_det = det
                                
                        if best_det:
                            bbox = best_det.location_data.relative_bounding_box
                            # absolute coords
                            x_center = int((bbox.xmin + bbox.width / 2) * width)
                            target_x = max(0, min(x_center, width)) # Clamp
                            found_face = True
                            
                    # Smooth tracking: move 30% towards target (lerp)
                    prev_center_x = int(prev_center_x + (target_x - prev_center_x) * 0.3)
                    
                    face_data.append({
                        "frame": frame_idx,
                        "timestamp": frame_idx / fps,
                        "center_x": prev_center_x,
                        "found_face": found_face
                    })
                    
                frame_idx += 1
                
        cap.release()
        return {
            "fps": fps,
            "width": width,
            "height": height,
            "tracking": face_data
        }

    def process_message(self, job: dict) -> bool:
        job_id = job.get('job_id')
        clip_id = job.get('clip_id')
        clip_path = job.get('clip_path')

        if not all([job_id, clip_id, clip_path]):
            logger.error("Invalid face detection job format")
            return False

        logger.info(f"Processing face detection for clip {clip_id}")
        self.update_job_state(job_id, "detecting_faces")

        try:
            with tempfile.TemporaryDirectory() as tmpdir:
                video_local = os.path.join(tmpdir, "clip.mp4")
                face_data_local = os.path.join(tmpdir, "face_data.json")
                
                logger.info("Downloading clip...")
                self.minio.download_file("clips", clip_path.replace("clips/", ""), video_local)
                
                logger.info("Running MediaPipe tracking...")
                tracking_data = self.detect_faces(video_local)
                tracking_data['clip_id'] = clip_id
                
                with open(face_data_local, 'w', encoding='utf-8') as f:
                    json.dump(tracking_data, f)
                    
                # Upload face data (store next to clips or processing)
                # Keep it simple, just make a process_data bucket, or reuse 'clips' bucket with .json ext
                face_data_object = f"{clip_id}_faces.json"
                self.minio.upload_file("clips", face_data_object, face_data_local, "application/json")
                
                # Publish to Process Video
                next_job = {
                    "job_id": job_id,
                    "clip_id": clip_id,
                    "clip_path": clip_path,
                    "face_data_path": f"clips/{face_data_object}",
                    "retry_count": 0
                }
                
                self.rmq.publish("job.process_video", next_job)
                
            return True

        except Exception as e:
            logger.error(f"Failed to detect faces: {e}")
            self.update_job_state(job_id, "failed") # Assuming clip failure implies job failure. In reality, clip failures should be localized.
            return False

    def start(self):
        self.rmq.consume("q.detect_faces", "job.detect_faces", self.process_message)
