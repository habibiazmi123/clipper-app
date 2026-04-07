from setuptools import setup, find_packages

setup(
    name="clipper_shared",
    version="0.1.0",
    packages=find_packages(),
    install_requires=[
        "pika==1.3.2",
        "minio==7.2.4",
        "redis==5.0.1",
    ],
)
