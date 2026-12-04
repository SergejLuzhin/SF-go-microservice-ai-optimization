import os

from locust import HttpUser, between, task


class AnalyzeUser(HttpUser):
    wait_time = between(0.0, float(os.environ.get("LOCUST_WAIT_MAX", "0.1")))

    @task
    def get_analyze(self):
        self.client.get("/analyze")