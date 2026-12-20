/// Signed Business checks for the disposable two-company fixture only.
library;

import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter/foundation.dart' show debugPrint;
import 'package:flutter_test/flutter_test.dart';

import 'fixture_support.dart';

Future<void> checkBranchAccess(Uri origin, OriginProof proof) async {
  final company = fixture('SECOND');
  final given = fixture('BRANCH');
  final sibling = fixture('SIBLING');
  final foreign = fixture('FOREIGN');
  if (origin.scheme != 'http' ||
      origin.host != '127.0.0.1' ||
      !origin.hasPort ||
      origin.userInfo.isNotEmpty ||
      proof.origin != Origin.business ||
      proof.organisationId != company ||
      ![given, sibling, foreign, company].every(uuidV7.hasMatch) ||
      {given, sibling, foreign}.length != 3) {
    throw StateError(
      'Expected distinct branches on a disposable Business host.',
    );
  }

  final client = HttpClient()..findProxy = (_) => 'DIRECT';
  Future<Map<String, dynamic>> call(
    String label,
    String path,
    int status, {
    String? code,
    bool create = false,
  }) async {
    final request = await client.openUrl(
      create ? 'POST' : 'GET',
      origin.resolve('/api/v1/business/$path'),
    );
    request.followRedirects = false;
    request.headers.set(
      HttpHeaders.authorizationHeader,
      'Bearer ${proof.accessToken}',
    );
    if (create) {
      request.headers.contentType = ContentType.json;
      request.headers.set('Idempotency-Key', 'forbidden-branch-write');
      request.write(jsonEncode({'name': 'Forbidden branch'}));
    }
    final response = await request.close();
    debugPrint('PO_STAFF_BRANCH $label ${response.statusCode}');
    final raw = await response.transform(utf8.decoder).join();
    final body = jsonDecode(raw) as Map<String, dynamic>;
    expect(response.statusCode, status);
    if (code != null) {
      expect(body['error']?['code'] == code, isTrue);
      expect(body['data'] == null, isTrue);
      return {};
    }
    return body['data'] as Map<String, dynamic>;
  }

  try {
    final self = await call('self', 'staff/me', 200);
    expect(self['kind'] == 'EMPLOYEE' && self['status'] == 'ACTIVE', isTrue);
    expect(self['role_id'] == fixture('BRANCH_ROLE'), isTrue);
    expect(self['scope_kind'] == 'BRANCH' && self['scope_id'] == given, isTrue);
    final grant = (self['grants'] as List).single;
    expect(
      grant['scope_kind'] == 'BRANCH' && grant['scope_id'] == given,
      isTrue,
    );
    expect(
      grant['capability'] == 'hierarchy:read' && grant['deny'] == false,
      isTrue,
    );
    final branches = await call('list', 'branches', 200);
    expect((branches['items'] as List).single['id'] == given, isTrue);
    final selected = await call('read', 'branches/$given', 200);
    expect(
      selected['id'] == given && selected['organisation_id'] == company,
      isTrue,
    );
    await call('sibling', 'branches/$sibling', 403, code: 'PERMISSION_DENIED');
    await call('foreign', 'branches/$foreign', 404, code: 'RESOURCE_NOT_FOUND');
    await call(
      'write',
      'branches',
      403,
      code: 'PERMISSION_DENIED',
      create: true,
    );
  } finally {
    client.close(force: true);
  }
}

Future<void> checkCrossScope(
  Uri origin,
  Selection selected,
  Workspace other,
) async {
  if (origin.scheme != 'http' ||
      origin.host != '127.0.0.1' ||
      !origin.hasPort ||
      origin.userInfo.isNotEmpty ||
      selected.workspace.id == other.id ||
      !uuidV7.hasMatch(other.id)) {
    throw StateError(
      'Expected another workspace on the disposable local host.',
    );
  }
  final client = HttpClient()..findProxy = (_) => 'DIRECT';
  try {
    for (final (method, path, status, code) in const [
      ('GET', 'properties', 403, 'PERMISSION_DENIED'),
      ('POST', 'switch', 404, 'RESOURCE_NOT_FOUND'),
    ]) {
      final request = await client.openUrl(
        method,
        origin.resolve(
          '/api/v1/property-operations/workspaces/${other.id}/$path',
        ),
      );
      request.followRedirects = false;
      request.headers.set(
        HttpHeaders.authorizationHeader,
        'Bearer ${selected.session.accessToken}',
      );
      final response = await request.close();
      debugPrint('PO_STAFF_CROSS $path ${response.statusCode}');
      final raw = await response.transform(utf8.decoder).join();
      expect(response.statusCode, status);
      final result = jsonDecode(raw) as Map<String, dynamic>;
      expect(result['error']?['code'] == code, isTrue);
      expect(result['data'] == null && !raw.contains(other.id), isTrue);
    }
  } finally {
    client.close(force: true);
  }
}
