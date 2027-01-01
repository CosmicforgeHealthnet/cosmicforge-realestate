import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'generated.dart';

String intent() =>
    base64Url.encode(List.generate(24, (_) => Random.secure().nextInt(256)));

int retrySeconds(String? raw, DateTime now) {
  if (raw == null || raw.isEmpty) {
    return 0;
  }
  try {
    final seconds =
        int.tryParse(raw) ??
        (HttpDate.parse(raw).difference(now).inMilliseconds / 1000).ceil();
    return seconds > 0 && seconds <= 86400 ? seconds : 0;
  } on HttpException {
    return 0;
  } on FormatException {
    return 0;
  }
}

class GatewayError implements Exception {
  final int status;
  final String code;
  final int retryAfter;
  const GatewayError(this.status, this.code, [this.retryAfter = 0]);
  @override
  String toString() => status == 429 && retryAfter > 0
      ? 'Too many attempts. Try again in $retryAfter seconds.'
      : code == 'PAYOUT_REVIEW'
      ? 'Check Payout requests before continuing. This request may already be recorded. Refresh to see the latest status.'
      : code == 'INVALID_LISTING_TERMS'
      ? 'Check the details for this offer, including overnight times or the title document.'
      : code == 'DOCUMENT_NOT_READY'
      ? 'The PDF is being prepared or checked. Try the download again shortly.'
      : code == 'DOCUMENT_FAILED'
      ? 'Your submitted report is safe. The PDF could not be prepared. Contact support with the report reference.'
      : code == 'CLOSURE_BLOCKED'
      ? 'Resolve open obligations and handovers before closing your account.'
      : code == 'EVIDENCE_NOT_READY'
      ? 'Security checks are still running. Submit again shortly.'
      : code == 'INVALID_RECOVERY'
      ? 'This recovery is no longer available. Request a new code.'
      : code == 'STEP_UP_REQUIRED'
      ? 'Confirm your identity with a security code, then try again.'
      : switch (status) {
          401 => 'Sign in again to continue.',
          403 => 'Access is unavailable in this workspace.',
          404 => 'This record is no longer available.',
          409 => 'This record changed. Refresh and review it again.',
          429 => 'Please wait before trying again.',
          400 || 422 => 'Check your details and try again.',
          _ =>
            'Unable to confirm the result. Check your connection and refresh.',
        };
}

class Gateway {
  static const defaultUrl = String.fromEnvironment(
    'PM_GATEWAY',
    defaultValue: 'http://10.0.2.2:8080',
  );
  final Uri origin;
  final http.Client client;
  final FlutterSecureStorage storage;
  final expired = ValueNotifier(false);
  late final sdk = ManagerClient(send);
  Json? _session;
  Future<bool>? _rotating;
  bool picking = false;
  String? staffInvite;
  int _generation = 0;
  int get sessionGeneration => _generation;
  Gateway({
    String url = defaultUrl,
    http.Client? transport,
    this.storage = const FlutterSecureStorage(),
  }) : origin = Uri.parse(url),
       client = transport ?? http.Client() {
    if (origin.userInfo.isNotEmpty ||
        origin.hasQuery ||
        origin.hasFragment ||
        origin.host.isEmpty ||
        !['', '/'].contains(origin.path) ||
        origin.scheme != 'https' &&
            !(kDebugMode &&
                origin.scheme == 'http' &&
                ['127.0.0.1', 'localhost', '10.0.2.2'].contains(origin.host))) {
      throw const GatewayError(500, 'INVALID_GATEWAY');
    }
  }
  String get storageKey =>
      'pm.session.${base64Url.encode(utf8.encode(origin.origin))}';
  // Serialise secure-store operations. Sign-out invalidates the session
  // immediately, even when a write has already crossed the platform channel.
  Future<void> _tail = Future.value();
  Future<T> _serial<T>(Future<T> Function() work) {
    final result = _tail.then((_) => work());
    _tail = result.then<void>((_) {}, onError: (Object _) {});
    return result;
  }

  // The random label only separates installations in the device list.
  // It carries no credentials and is scoped to this gateway.
  Future<String> _deviceId() => _serial(() async {
    final k = '$storageKey.device';
    final stored = await storage.read(key: k);
    if (stored != null && RegExp(r'^[A-Za-z0-9_-]{32}$').hasMatch(stored)) {
      return stored;
    }
    final created = intent();
    await storage.write(key: k, value: created);
    return created;
  });

  Future<bool> restore() {
    final generation = _generation;
    return _serial(() async {
      if (generation != _generation) return false;
      final raw = await storage.read(key: storageKey);
      if (raw == null || generation != _generation) return false;
      _session = jsonDecode(raw) as Json;
      expired.value = false;
      return true;
    });
  }

  Future<void> clear() {
    _generation++;
    _rotating = null;
    _session = null;
    staffInvite = null;
    final removal = _serial(() => storage.delete(key: storageKey));
    expired.value = true;
    return removal;
  }

  Future<void> remember(Json data) async {
    _validate(data);
    final generation = ++_generation;
    _rotating = null;
    _session = null;
    if (!await _save(data, generation)) {
      throw const GatewayError(401, 'SIGNED_OUT');
    }
  }

  void _validate(Json data) {
    final t = P035Result(data);
    if (t.access_token.isEmpty ||
        t.refresh_token.isEmpty ||
        DateTime.tryParse(t.access_token_expires_at) == null) {
      throw const GatewayError(502, 'INVALID_TOKENS');
    }
  }

  Future<bool> _save(Json data, int generation) => _serial(() async {
    if (generation != _generation) return false;
    await storage.delete(key: '$storageKey.recovery');
    if (generation != _generation) return false;
    await storage.write(key: storageKey, value: jsonEncode(data));
    if (generation != _generation) return false;
    _session = data;
    expired.value = false;
    return true;
  });

  Future<bool> _refresh() async {
    final generation = _generation;
    try {
      final tokens = await sdk.p038(
        body: P038Body({'refresh_token': _session!['refresh_token']}),
      );
      if (generation != _generation) return false;
      _validate(tokens.data);
      return await _save(tokens.data, generation);
    } on GatewayError catch (e) {
      if (generation != _generation) return false;
      if ([401, 403].contains(e.status)) {
        await clear();
        return false;
      }
      rethrow;
    } finally {
      if (generation == _generation) _rotating = null;
    }
  }

  Future<Json> send(
    String ref, {
    Json? path,
    Json? query,
    Json? body,
    String? key,
  }) async {
    const media = {
      'mediaStart': {
        'method': 'POST',
        'path': '/api/v1/media/uploads',
        'auth': true,
        'keyed': true,
        'query': [],
      },
      'mediaFinish': {
        'method': 'POST',
        'path': '/api/v1/media/{id}/complete',
        'auth': true,
        'keyed': true,
        'query': [],
      },
      'mediaStatus': {
        'method': 'GET',
        'path': '/api/v1/media/{id}',
        'auth': true,
        'query': [],
      },
    };
    final route = routes[ref] ?? media[ref]!;
    final auth = route['auth'] == true;
    if (auth && _session == null) throw const GatewayError(401, 'SIGNED_OUT');
    if (route['keyed'] == true && key == null) {
      throw ArgumentError('An intent key is required');
    }
    final method = route['method'] as String;
    final url = origin
        .resolve(
          (route['path'] as String).replaceAllMapped(RegExp(r'\{(\w+)\}'), (m) {
            final value = path?[m[1]] as String?;
            if (value == null ||
                !RegExp(
                  r'^(OWNER|BUSINESS|[a-fA-F0-9-]{36})$',
                ).hasMatch(value)) {
              throw const GatewayError(400, 'INVALID_ID');
            }
            return value;
          }),
        )
        .replace(
          queryParameters: {
            for (final e in (query ?? <String, dynamic>{}).entries)
              if (e.value != null && (route['query'] as List).contains(e.key))
                e.key: e.value.toString(),
          },
        );
    final generation = _generation;
    final device = ref == 'P035' ? await _deviceId() : null;
    String? sentToken;
    Future<http.Response> request() async {
      if (auth) {
        if (generation != _generation || _session == null) {
          throw const GatewayError(401, 'SIGNED_OUT');
        }
        sentToken = _session!['access_token'] as String;
      }
      final req = http.Request(method, url)..followRedirects = false;
      req.headers.addAll({
        'Content-Type': 'application/json',
        'X-Device-Platform': Platform.isIOS ? 'IOS' : 'ANDROID',
        if (device != null) ...{
          'X-Device-ID': device,
          'X-Device-Name': Platform.isIOS
              ? 'Ownesto on iOS'
              : 'Ownesto on Android',
        },
        if (auth) 'Authorization': 'Bearer $sentToken',
        'Idempotency-Key': ?key,
      });
      if (body != null) req.body = jsonEncode(body);
      return http.Response.fromStream(
        await client.send(req).timeout(const Duration(seconds: 25)),
      ).timeout(const Duration(seconds: 30));
    }

    if (auth &&
        DateTime.parse(
          _session!['access_token_expires_at'],
        ).isBefore(DateTime.now().add(const Duration(seconds: 15))) &&
        !await (_rotating ??= _refresh())) {
      throw const GatewayError(401, 'SIGNED_OUT');
    }
    var response = await request();
    if (auth && generation != _generation) {
      throw const GatewayError(401, 'SIGNED_OUT');
    }
    if (auth &&
        response.statusCode == 401 &&
        method == 'GET' &&
        (sentToken != _session?['access_token'] ||
            await (_rotating ??= _refresh()))) {
      response = await request();
    }
    if (auth && generation != _generation) {
      throw const GatewayError(401, 'SIGNED_OUT');
    }
    // A non-idempotent request using the previous access token might
    // finish after a parallel read has rotated it. Never replay that write.
    if (auth &&
        response.statusCode == 401 &&
        sentToken == _session?['access_token']) {
      await clear();
    }
    if (response.statusCode == 204) return {};
    final failed = response.statusCode < 200 || response.statusCode >= 300;
    Object? payload;
    try {
      payload = jsonDecode(utf8.decode(response.bodyBytes));
    } on FormatException {
      throw GatewayError(
        failed ? response.statusCode : 502,
        'INVALID_RESPONSE',
      );
    }
    if (failed) {
      final error = payload is Json ? payload['error'] : null;
      final code = error is Json ? error['code'] : null;
      throw GatewayError(
        response.statusCode,
        code is String ? code : 'FAILED',
        response.statusCode == 429
            ? retrySeconds(response.headers['retry-after'], DateTime.now())
            : 0,
      );
    }
    if (payload is! Json) throw const GatewayError(502, 'INVALID_RESPONSE');
    final data = payload['data'];
    if (data is List) return {'items': data};
    if (data is! Json) throw const GatewayError(502, 'INVALID_RESPONSE');
    return data;
  }
}
