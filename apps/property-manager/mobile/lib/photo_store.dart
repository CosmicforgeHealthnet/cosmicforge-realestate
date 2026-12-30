import 'dart:convert';
import 'dart:io';
import 'package:cryptography/cryptography.dart';
import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';
import 'gateway.dart';

/// Each photo gets its own random key. Only the OS-secured queue retains
/// that key. The support directory contains nonce, ciphertext and MAC only.
class VisitPhotos {
  const VisitPhotos({this.root});
  final Directory? root;

  Future<File> _file(String id) async {
    if (!RegExp(r'^[A-Za-z0-9_-]{32}$').hasMatch(id)) {
      throw const GatewayError(400, 'INVALID_OPERATION');
    }
    final base = root ?? await getApplicationSupportDirectory();
    final dir = Directory('${base.path}/visit-evidence');
    await dir.create(recursive: true);
    return File('${dir.path}/$id.bin');
  }

  Future<String> save(String id, String scope, Uint8List bytes) async {
    final f = await _file(id);
    final result = await compute(_seal, (bytes, scope));
    await f.writeAsBytes(result.$1, flush: true);
    return result.$2;
  }

  Future<Uint8List> read(String id, String scope, String key) async {
    final f = await _file(id);
    if (!await f.exists() || await f.length() > 15 * 1024 * 1024 + 28) {
      throw const GatewayError(422, 'INVALID_PHOTO');
    }
    return compute(_open, (await f.readAsBytes(), scope, key));
  }

  Future<void> erase(String id) async {
    final f = await _file(id);
    if (await f.exists()) {
      await f.delete();
    }
  }
}

Future<(Uint8List, String)> _seal((Uint8List, String) value) async {
  final cipher = AesGcm.with256bits();
  final key = await cipher.newSecretKey();
  final box = await cipher.encrypt(
    value.$1,
    secretKey: key,
    aad: utf8.encode(value.$2),
  );
  return (
    Uint8List.fromList(box.concatenation()),
    base64Encode(await key.extractBytes()),
  );
}

Future<Uint8List> _open((Uint8List, String, String) value) async {
  final box = SecretBox.fromConcatenation(
    value.$1,
    nonceLength: 12,
    macLength: 16,
  );
  final bytes = await AesGcm.with256bits().decrypt(
    box,
    secretKey: SecretKey(base64Decode(value.$3)),
    aad: utf8.encode(value.$2),
  );
  return Uint8List.fromList(bytes);
}
