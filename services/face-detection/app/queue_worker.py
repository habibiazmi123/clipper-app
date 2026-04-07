import os
import json
import logging
import time
import tempfile
import redis
import warnings
warnings.filterwarnings("ignore", category=UserWarning, module="google.protobuf")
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
        
        prev_center_x = width // 2
        active_face_id = None
        tracked_faces = {}  # id -> {last_pos:(x,y), speaker_score: float}
        next_id = 0
        
        # EMA alpha for lips to speaker score
        alpha = 0.15
        
        mp_face_mesh = mp.solutions.face_mesh
        
        with mp_face_mesh.FaceMesh(
            static_image_mode=False,
            max_num_faces=5,
            refine_landmarks=True,
            min_detection_confidence=0.5,
            min_tracking_confidence=0.5
        ) as face_mesh:
            while cap.isOpened():
                success, image = cap.read()
                if not success:
                    break
                    
                if frame_idx % 3 == 0:
                    image_rgb = cv2.cvtColor(image, cv2.COLOR_BGR2RGB)
                    results = face_mesh.process(image_rgb)
                    
                    target_x = prev_center_x
                    found_face = False
                    
                    if results.multi_face_landmarks:
                        current_frame_faces = []
                        
                        # Process all currently detected faces
                        for face_landmarks in results.multi_face_landmarks:
                            nose = face_landmarks.landmark[1]
                            upper_lip = face_landmarks.landmark[13]
                            lower_lip = face_landmarks.landmark[14]
                            lip_dist = abs(upper_lip.y - lower_lip.y)
                            
                            current_frame_faces.append({
                                'pos': (nose.x, nose.y),
                                'lip_dist': lip_dist,
                                'landmarks': face_landmarks
                            })
                            
                        # Assign IDs to current faces based on proximity to previous tracks
                        assigned_faces = []
                        for curr_face in current_frame_faces:
                            best_id = None
                            min_dist = float('inf')
                            
                            for tid, tinfo in tracked_faces.items():
                                dist = ((curr_face['pos'][0] - tinfo['last_pos'][0])**2 + (curr_face['pos'][1] - tinfo['last_pos'][1])**2)**0.5
                                if dist < 0.1 and dist < min_dist: # 0.1 is arbitrary threshold for normalized coordinates
                                    min_dist = dist
                                    best_id = tid
                                    
                            if best_id is not None:
                                assigned_faces.append((best_id, curr_face))
                                # Temporary remove from tracked_faces so it doesn't get matched twice
                                # (In a robust system we'd use Hungarian matching, but this is fine for few faces)
                                tracked_faces[best_id]['last_pos'] = curr_face['pos']
                                tracked_faces[best_id]['speaker_score'] = alpha * curr_face['lip_dist'] + (1 - alpha) * tracked_faces[best_id].get('speaker_score', 0.0)
                            else:
                                assigned_faces.append((next_id, curr_face))
                                tracked_faces[next_id] = {
                                    'last_pos': curr_face['pos'],
                                    'speaker_score': curr_face['lip_dist']
                                }
                                next_id += 1
                                
                        # We should ideally prune lost faces but for short clips we can just keep them.
                        
                        # Find the face with the highest smoothed speaker score this frame
                        best_face_id = None
                        max_score = -1.0
                        
                        for fp_id, fp_data in assigned_faces:
                            score = tracked_faces[fp_id]['speaker_score']
                            if score > max_score:
                                max_score = score
                                best_face_id = fp_id
                                
                        # Hysteresis switch: only switch active ID if new score is significantly higher, or if active face disappeared
                        active_is_present = any(fid == active_face_id for fid, _ in assigned_faces)
                        
                        if best_face_id is not None:
                            if not active_is_present or active_face_id is None:
                                active_face_id = best_face_id
                            elif best_face_id != active_face_id:
                                # Switch threshold: must be 20% louder/more open
                                if tracked_faces[best_face_id]['speaker_score'] > 1.2 * tracked_faces[active_face_id]['speaker_score']:
                                    active_face_id = best_face_id
                                    
                        # Update target_x based on active_face_id
                        if active_face_id is not None:
                            # find the face data
                            active_face = next((f for f_id, f in assigned_faces if f_id == active_face_id), None)
                            if active_face:
                                x_center = int(active_face['pos'][0] * width)
                                target_x = max(0, min(x_center, width)) 
                                found_face = True
                            
                    # Smooth tracking: move 10% towards target (soft pan)
                    prev_center_x = int(prev_center_x + (target_x - prev_center_x) * 0.1)
                    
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
                    "start_time": job.get('start_time', 0.0),
                    "end_time": job.get('end_time', 0.0),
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
