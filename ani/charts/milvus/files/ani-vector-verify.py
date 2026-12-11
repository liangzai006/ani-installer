"""Check Milvus APIs and its collection's S3 data; always drop the test collection."""

import os
import signal
import time
import uuid

import boto3
from botocore.config import Config
from pymilvus import DataType, MilvusClient


def required(name):
    value = os.environ.get(name, "")
    if not value:
        raise RuntimeError(f"{name} is required")
    return value


def interrupted(signum, frame):
    raise SystemExit(f"Milvus verification interrupted by signal {signum}")


def main():
    endpoint, ca = required("S3_ENDPOINT"), required("S3_CA_PATH")
    if not endpoint.startswith("https://") or not os.path.isfile(ca):
        raise RuntimeError("S3 verification requires HTTPS and a mounted public CA")
    bucket = required("S3_BUCKET")
    root = required("S3_ROOT_PATH").strip("/")
    if not root:
        raise RuntimeError("S3_ROOT_PATH must not be empty")
    s3 = boto3.client(
        "s3", endpoint_url=endpoint, verify=ca,
        aws_access_key_id=required("AWS_ACCESS_KEY_ID"),
        aws_secret_access_key=required("AWS_SECRET_ACCESS_KEY"),
        region_name=required("AWS_DEFAULT_REGION"),
        config=Config(connect_timeout=5, read_timeout=10, retries={"max_attempts": 2},
                      s3={"addressing_style": "path"}),
    )
    milvus = None
    attempted = False
    collection = "kk_verify_" + uuid.uuid4().hex
    try:
        milvus = MilvusClient(uri=required("MILVUS_URI"), timeout=30)
        if milvus.has_collection(collection_name=collection, timeout=30):
            raise RuntimeError("verification collection already exists")
        schema = MilvusClient.create_schema(auto_id=False, enable_dynamic_field=False)
        schema.add_field(field_name="id", datatype=DataType.INT64, is_primary=True)
        schema.add_field(field_name="vector", datatype=DataType.FLOAT_VECTOR, dim=3)
        # Record intent before the RPC: a lost create response must still clean up.
        attempted = True
        milvus.create_collection(collection_name=collection, schema=schema, timeout=30)
        description = milvus.describe_collection(collection_name=collection, timeout=30)
        collection_id = str(description["collection_id"])
        if not collection_id.isdigit():
            raise RuntimeError("Milvus returned an invalid collection ID")
        inserted = milvus.insert(collection_name=collection, timeout=30, data=[
            {"id": 101, "vector": [1.0, 0.0, 0.0]},
            {"id": 202, "vector": [0.0, 1.0, 0.0]},
            {"id": 303, "vector": [0.0, 0.0, 1.0]},
        ])
        if inserted.get("insert_count") != 3:
            raise AssertionError("Milvus did not insert all three test vectors")
        # Scope flush to this collection; do not flush other applications' data.
        milvus.flush(collection_name=collection, timeout=120)
        params = milvus.prepare_index_params()
        params.add_index(field_name="vector", index_type="FLAT", metric_type="L2")
        milvus.create_index(collection_name=collection, index_params=params, timeout=120)
        milvus.load_collection(collection_name=collection, timeout=120)
        milvus.release_collection(collection_name=collection, timeout=30)
        milvus.load_collection(collection_name=collection, timeout=120)
        found = milvus.search(collection_name=collection, data=[[0.99, 0.01, 0.0]],
                              limit=1, search_params={"metric_type": "L2", "params": {}},
                              timeout=30)
        if not found or not found[0] or found[0][0]["id"] != 101:
            raise AssertionError("Milvus nearest-neighbor result differs from 101")
        # v2.6.24 binlogs are scoped by collection ID. Never attribute a
        # concurrent application's objects to this test by diffing the whole bucket.
        prefix = f"{root}/insert_log/{collection_id}/"
        deadline = time.monotonic() + 90
        key = None
        while time.monotonic() < deadline:
            result = s3.list_objects_v2(Bucket=bucket, Prefix=prefix, MaxKeys=1)
            if result.get("Contents"):
                key = result["Contents"][0]["Key"]
                break
            time.sleep(2)
        if not key or not key.startswith(prefix):
            raise AssertionError("Milvus flush produced no object for the test collection")
        body = s3.get_object(Bucket=bucket, Key=key)["Body"]
        try:
            if not body.read(1):
                raise AssertionError("Milvus S3 binlog is empty")
        finally:
            body.close()
    finally:
        try:
            if attempted and milvus.has_collection(collection_name=collection, timeout=30):
                milvus.drop_collection(collection_name=collection, timeout=30)
                if milvus.has_collection(collection_name=collection, timeout=30):
                    raise RuntimeError(f"test collection cleanup failed: {collection}")
        finally:
            try:
                if milvus is not None:
                    milvus.close()
            finally:
                s3.close()
    print(f"ANI-MILVUS-VECTOR-OK collection={collection} nearest_id=101 s3=verified cleanup=done")


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    main()
