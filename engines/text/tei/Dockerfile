# syntax=docker/dockerfile:1
# Hugging Face's text-embeddings-inference as it comes, with a model inside and
# its settings behind ours (start.sh). No code of ours serves a request.

FROM scratch AS model
# sentence-transformers/paraphrase-multilingual-mpnet-base-v2, Apache-2.0 (its
# README.md, kept beside the weights, is the model card). Baked in and checked,
# so a cold container needs no network.
ARG HF=https://huggingface.co/sentence-transformers/paraphrase-multilingual-mpnet-base-v2/resolve/4328cf26390c98c5e3c738b4460a05b95f4911f5
ADD --checksum=sha256:8b94b5c10efd3c3ca667e5ccd501314eb670cefbf7a465f0a3fc0928a1a0ab87 ${HF}/config.json /config.json
ADD --checksum=sha256:b8c64b5cece00d8424b4896ea75b512b6008576088497609dfeb6bd63e6d36b8 ${HF}/config_sentence_transformers.json /config_sentence_transformers.json
ADD --checksum=sha256:8f4b264b80206c830bebbdcae377e137925650a433b689343a63bdc9b3145460 ${HF}/modules.json /modules.json
ADD --checksum=sha256:70f4448f31320443fe3557cacea5abf2dcc4915dda8c80646bec9f3bb0aa5a1f ${HF}/sentence_bert_config.json /sentence_bert_config.json
ADD --checksum=sha256:2c3387be76557bd40970cec13153b3bbf80407865484b209e655e5e4729076b8 ${HF}/tokenizer.json /tokenizer.json
ADD --checksum=sha256:a37f83ada23e7887be6b88f4998927dbeac0038af301553c7cd5461413bf1a56 ${HF}/1_Pooling/config.json /1_Pooling/config.json
ADD --checksum=sha256:06184100d14bfb314649996e8e68d1aae5ec2efd6ff8865a7eec7e3741736154 ${HF}/README.md /README.md
ADD --checksum=sha256:b5722100700c48b74c9c199c5f39ff9493c94d1497f719e791d4bc3861d7714a ${HF}/model.safetensors /model.safetensors

# 1.10.1, pinned by digest. It was tried on an emulated Sandy Bridge (README,
# "Old processors"): try the next one there too before a bump.
FROM ghcr.io/huggingface/text-embeddings-inference:cpu-1.10.1@sha256:65757d88b73e0a897d63716e4069116e90789b3dd7524dab420133f175e3718f
COPY --from=model / /model/
COPY start.sh /start.sh
EXPOSE 8099
HEALTHCHECK --interval=10s --timeout=5s --start-period=60s --start-interval=1s \
    CMD curl -sf http://localhost:8099/health
ENTRYPOINT ["sh", "/start.sh"]
CMD []
