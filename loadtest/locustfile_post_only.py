import os
import time

from locust import HttpUser, between, task


class MetricsOnlyUser(HttpUser):
    wait_time = between(0.5, 2.0)

    @task
    def post_metric(self):
        ts = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        body = {
            "timestamp": ts,
            "cpu": 50.0,
            "rps": float(os.environ.get("LOCUST_RPS", "50.0")),
        }
        self.client.post("/metrics", json=body)