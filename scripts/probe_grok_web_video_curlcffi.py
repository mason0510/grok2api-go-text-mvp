#!/usr/bin/env python3
"""
账号级 Grok Web 视频能力探测器。

用途：使用单个账号自己的 access_token 与 proxy_url，直连 Grok Web reverse
接口完成最小视频生成探测。它不接受 OpenAI-compatible API key，也不会把
账号 token / 代理密码写入输出，避免把网关鉴权错误误判成账号能力错误。

输入：stdin JSON object，字段：
- account_id: 账号 ID
- name: 账号名称，可选
- access_token: Grok SSO token，必填
- proxy_url: 账号绑定代理，可选但线上建议必填
- prompt: 探测 prompt，可选
- timeout_seconds: 单请求超时秒数，可选
- browser: curl_cffi impersonate 值，可选，默认 chrome136

输出：stdout JSON object，只包含可审计状态与脱敏错误摘要。
"""

from __future__ import annotations

import asyncio
import json
import sys
import uuid
from typing import Any
from urllib.parse import urlparse

try:
    from curl_cffi.requests import AsyncSession
except Exception as exc:  # pragma: no cover - 运行环境依赖检查
    print(
        json.dumps(
            {
                "probe_method": "grok-web-curl-cffi",
                "probe_method_error": True,
                "error": f"缺少 curl_cffi 运行时: {exc}",
            },
            ensure_ascii=False,
        )
    )
    raise SystemExit(2)

MEDIA_POST_API = "https://grok.com/rest/media/post/create"
APP_CHAT_API = "https://grok.com/rest/app-chat/conversations/new"
DEFAULT_BROWSER = "chrome136"
DEFAULT_USER_AGENT = (
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) "
    "AppleWebKit/537.36 (KHTML, like Gecko) "
    "Chrome/136.0.0.0 Safari/537.36"
)
STATIC_STATSIG_ID = (
    "ZTpUeXBlRXJyb3I6IENhbm5vdCByZWFkIHByb3BlcnRpZXMgb2YgdW5kZWZpbmVkIChyZWFkaW5nICdjaGlsZE5vZGVzJyk="
)


def _text(response: Any) -> str:
    value = getattr(response, "text", "")
    if callable(value):
        value = value()
    if isinstance(value, bytes):
        return value.decode("utf-8", errors="replace")
    return str(value)


def _normalize_token(token: str) -> str:
    token = (token or "").strip()
    if token.startswith("sso="):
        token = token[4:]
    return "".join(token.split())


def _build_cookie(token: str) -> str:
    token = _normalize_token(token)
    return f"sso={token}; sso-rw={token}"


def _proxy_args(proxy_url: str) -> tuple[str | None, dict[str, str] | None, str]:
    proxy_url = (proxy_url or "").strip()
    if not proxy_url:
        return None, None, ""
    parsed = urlparse(proxy_url)
    scheme = parsed.scheme.lower()
    normalized = proxy_url
    if scheme == "socks5":
        normalized = proxy_url.replace("socks5://", "socks5h://", 1)
    elif scheme == "socks4":
        normalized = proxy_url.replace("socks4://", "socks4a://", 1)
    normalized_scheme = urlparse(normalized).scheme.lower()
    if normalized_scheme.startswith("socks"):
        return normalized, None, scheme
    return None, {"http": normalized, "https": normalized}, scheme


def _headers(token: str, request_id: str, user_agent: str) -> dict[str, str]:
    return {
        "Accept": "*/*",
        "Accept-Encoding": "gzip, deflate, br, zstd",
        "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
        "Baggage": "sentry-environment=production,sentry-release=d6add6fb0460641fd482d767a335ef72b9b6abb8,sentry-public_key=b311e0f2690c81f25e2c4cf6d4f7ce1c",
        "Cache-Control": "no-cache",
        "Content-Type": "application/json",
        "Cookie": _build_cookie(token),
        "Origin": "https://grok.com",
        "Pragma": "no-cache",
        "Priority": "u=1, i",
        "Referer": "https://grok.com/",
        "Sec-Ch-Ua": '"Google Chrome";v="136", "Chromium";v="136", "Not(A:Brand";v="24"',
        "Sec-Ch-Ua-Mobile": "?0",
        "Sec-Ch-Ua-Platform": '"macOS"',
        "Sec-Fetch-Dest": "empty",
        "Sec-Fetch-Mode": "cors",
        "Sec-Fetch-Site": "same-origin",
        "User-Agent": user_agent,
        "x-statsig-id": STATIC_STATSIG_ID,
        "x-xai-request-id": request_id,
    }


def _video_length_seconds(value: Any) -> int:
    try:
        seconds = int(value)
    except Exception:
        seconds = 6
    if seconds <= 0:
        return 6
    return min(seconds, 15)


def _resolution_name(size: str, quality: str) -> str:
    value = (size or "").lower().strip()
    quality = (quality or "").lower().strip()
    if quality == "high":
        return "720p"
    if "720" in value or "1024" in value or "1792" in value:
        return "720p"
    return "480p"


def _aspect_ratio(size: str) -> str:
    value = (size or "").lower().strip()
    if "1024x1792" in value or "9:16" in value:
        return "9:16"
    if "1792x1024" in value or "16:9" in value:
        return "16:9"
    if "1024x1024" in value or "1:1" in value:
        return "1:1"
    return "3:2"


def _chat_payload(prompt: str, post_id: str, seconds: int, size: str, quality: str) -> dict[str, Any]:
    return {
        "deviceEnvInfo": {
            "darkModeEnabled": False,
            "devicePixelRatio": 2,
            "screenHeight": 1329,
            "screenWidth": 2056,
            "viewportHeight": 1083,
            "viewportWidth": 2056,
        },
        "disableMemory": False,
        "disableSearch": False,
        "disableSelfHarmShortCircuit": False,
        "disableTextFollowUps": False,
        "enableImageGeneration": True,
        "enableImageStreaming": True,
        "enableSideBySide": True,
        "fileAttachments": [],
        "forceConcise": False,
        "forceSideBySide": False,
        "imageAttachments": [],
        "imageGenerationCount": 2,
        "isAsyncChat": False,
        "isReasoning": False,
        "message": f"{prompt} --mode=normal",
        "modelMode": None,
        "modelName": "grok-3",
        "responseMetadata": {
            "requestModelDetails": {"modelId": "grok-3"},
            "modelConfigOverride": {
                "modelMap": {
                    "videoGenModelConfig": {
                        "aspectRatio": _aspect_ratio(size),
                        "parentPostId": post_id,
                        "resolutionName": _resolution_name(size, quality),
                        "videoLength": _video_length_seconds(seconds),
                    }
                }
            },
        },
        "returnImageBytes": False,
        "returnRawGrokInXaiRequest": False,
        "sendFinalMetadata": True,
        "temporary": False,
        "toolOverrides": {"videoGen": True},
    }


def _is_method_error(status: int, message: str) -> bool:
    text = (message or "").lower()
    if status == 0:
        return True
    if status == 403 and ("anti-bot" in text or "request rejected" in text or "cloudflare" in text):
        return True
    return False


async def _probe(payload: dict[str, Any]) -> dict[str, Any]:
    account_id = str(payload.get("account_id") or "")
    name = str(payload.get("name") or "")
    token = _normalize_token(str(payload.get("access_token") or ""))
    proxy_url = str(payload.get("proxy_url") or "")
    prompt = str(
        payload.get("prompt")
        or "token+proxy video probe: a red ball rolling on a desk, cinematic, 6 seconds"
    )
    seconds = _video_length_seconds(payload.get("seconds") or 6)
    size = str(payload.get("size") or "")
    quality = str(payload.get("quality") or "")
    timeout = float(payload.get("timeout_seconds") or 180)
    browser = str(payload.get("browser") or DEFAULT_BROWSER)
    user_agent = str(payload.get("user_agent") or DEFAULT_USER_AGENT)
    request_id = str(payload.get("request_id") or f"video-probe-curlcffi-{uuid.uuid4()}")

    proxy_arg, proxies_arg, proxy_scheme = _proxy_args(proxy_url)
    result: dict[str, Any] = {
        "probe_method": "grok-web-curl-cffi",
        "account_id": account_id,
        "name": name,
        "request_id": request_id,
        "browser": browser,
        "proxy_scheme": proxy_scheme,
        "media_status": 0,
        "chat_status": 0,
        "http_status": 0,
        "post_id_present": False,
        "video_url_present": False,
        "video_url": "",
        "video_capable": False,
        "probe_method_error": False,
        "stream_line_count": 0,
        "error": "",
    }

    if not token:
        result.update({"probe_method_error": True, "error": "账号 access_token 为空"})
        return result

    headers = _headers(token, request_id, user_agent)
    async with AsyncSession() as session:
        try:
            media_resp = await session.post(
                MEDIA_POST_API,
                headers=headers,
                data=json.dumps({"mediaType": "MEDIA_POST_TYPE_VIDEO", "prompt": prompt}).encode(),
                timeout=timeout,
                proxy=proxy_arg,
                proxies=proxies_arg,
                impersonate=browser,
            )
        except Exception as exc:
            result.update({"probe_method_error": True, "error": f"media post 请求失败: {exc}"})
            return result

        result["media_status"] = int(media_resp.status_code)
        result["http_status"] = int(media_resp.status_code)
        media_body = _text(media_resp)
        if media_resp.status_code != 200:
            result["error"] = f"media post failed: {media_resp.status_code} | {media_body[:500]}"
            result["probe_method_error"] = _is_method_error(media_resp.status_code, result["error"])
            return result

        try:
            post_id = (json.loads(media_body).get("post") or {}).get("id") or ""
        except Exception as exc:
            result.update({"probe_method_error": True, "error": f"解析 media post 响应失败: {exc}"})
            return result
        result["post_id_present"] = bool(post_id)
        if not post_id:
            result.update({"probe_method_error": True, "error": "media post 响应缺少 post.id"})
            return result

        try:
            chat_resp = await session.post(
                APP_CHAT_API,
                headers=headers,
                data=json.dumps(_chat_payload(prompt, post_id, seconds, size, quality)).encode(),
                timeout=timeout,
                stream=True,
                proxy=proxy_arg,
                proxies=proxies_arg,
                impersonate=browser,
            )
        except Exception as exc:
            result.update({"probe_method_error": True, "error": f"app-chat 请求失败: {exc}"})
            return result

        result["chat_status"] = int(chat_resp.status_code)
        result["http_status"] = int(chat_resp.status_code)
        if chat_resp.status_code != 200:
            body = _text(chat_resp)
            result["error"] = f"app-chat failed: {chat_resp.status_code} | {body[:500]}"
            result["probe_method_error"] = _is_method_error(chat_resp.status_code, result["error"])
            return result

        line_count = 0
        async for line in chat_resp.aiter_lines():
            line_count += 1
            text = line.decode("utf-8", errors="replace") if isinstance(line, bytes) else str(line)
            if "videoUrl" in text:
                try:
                    parsed = json.loads(text.removeprefix("data:").strip())
                    video_url = (
                        (((parsed.get("result") or {}).get("response") or {}).get("streamingVideoGenerationResponse") or {}).get("videoUrl")
                        or ""
                    )
                    result["video_url"] = str(video_url)
                except Exception:
                    result["video_url"] = ""
                result["video_url_present"] = True
                if result["video_url"]:
                    result["video_capable"] = True
                    break
        result["stream_line_count"] = line_count
        if result["video_url_present"] and not result["video_url"]:
            result["probe_method_error"] = True
            result["error"] = "app-chat 视频流出现 videoUrl 字段但未解析到有效 URL"
        if not result["video_url_present"]:
            result["probe_method_error"] = True
            result["error"] = "app-chat 视频流未返回 videoUrl"
        return result


def main() -> int:
    try:
        payload = json.loads(sys.stdin.read())
    except Exception as exc:
        print(json.dumps({"probe_method": "grok-web-curl-cffi", "probe_method_error": True, "error": f"读取输入 JSON 失败: {exc}"}, ensure_ascii=False))
        return 2
    result = asyncio.run(_probe(payload))
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if not result.get("probe_method_error") else 1


if __name__ == "__main__":
    raise SystemExit(main())
