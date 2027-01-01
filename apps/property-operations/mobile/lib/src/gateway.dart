import 'dart:convert' show utf8, jsonDecode;
import 'owner_grants.dart';
import 'company_rules.dart';
import 'inventory_types.dart';
import 'dart:math';
import 'dart:typed_data' show BytesBuilder;

import 'package:crypto/crypto.dart';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';

import 'approval_actions.dart';
import 'canonical_models.dart';
import 'models.dart';

part 'dashboard_data.dart';
part 'business_analytics.dart';
part 'stock_gateway.dart';
part 'stay_desk_gateway.dart';
part 'register_gateway.dart';
part 'listing_market_gateway.dart';
part 'listing_media.dart';
part 'property_gateway.dart';
part 'utility_gateway.dart';
part 'charge_gateway.dart';
part 'company_gateway.dart';
part 'push_gateway.dart';
part 'security_gateway.dart';
part 'staff_gateway.dart';
part 'customer_gateway.dart';
part 'customer_records_gateway.dart';
part 'supply_gateway.dart';
part 'tender_gateway.dart';
part 'supplier_expense_gateway.dart';
part 'supplier_visit_gateway.dart';
part 'project_gateway.dart';
part 'project_billing.dart';
part 'site_gateway.dart';
part 'passport_gateway.dart';
part 'authority_gateway.dart';
part 'policy_gateway.dart';
part 'owner_profile_gateway.dart';
part 'privacy_gateway.dart';
part 'hierarchy_gateway.dart';
part 'staff_transition_gateway.dart';
part 'professional_gateway.dart';
part 'property_advice_gateway.dart';
part 'company_work_gateway.dart';
part 'company_offers_gateway.dart';
part 'company_inventory_gateway.dart';
part 'company_approval_terms.dart';
part 'delivered_gateway.dart';
part 'room_gateway.dart';
part 'handover_gateway.dart';
part 'quality_gateway.dart';
part 'calendar_gateway.dart';
part 'proposal_gateway.dart';
part 'mandates_gateway.dart';
part 'mandate_register_gateway.dart';
part 'professional_billing.dart';
part 'charge_approval.dart';
part 'reports_gateway.dart';
part 'operations_gateway.dart';
part 'repair_gateway.dart';
part 'stay_gateway.dart';
part 'facility_gateway.dart';
part 'inquiries_gateway.dart';
part 'account_link_gateway.dart';
part 'viewing_gateway.dart';
part 'visit_gateway.dart';
part 'rental_gateway.dart';
part 'agreement_gateway.dart';
part 'claims_gateway.dart';
part 'sale_gateway.dart';
part 'title_gateway.dart';
part 'rights_gateway.dart';
part 'management_gateway.dart';
part 'manager_directory_gateway.dart';
part 'manager_agreements_gateway.dart';
part 'manager_oversight_gateway.dart';
part 'dispute_gateway.dart';
part 'tenancy_gateway.dart';
part 'deposit.dart';
part 'tenancy_notice.dart';
part 'identity_link.dart';
part 'recovery_gateway.dart';
part 'evidence_gateway.dart';

typedef _Json = Map<String, dynamic>;

_Json _object(dynamic value) {
  if (value is! _Json) throw Problem.contract;
  return value;
}

String _text(_Json o, String key) {
  final v = o[key];
  if (v is! String || v.trim().isEmpty) throw Problem.contract;
  return v;
}

String _id(_Json o, String key) {
  final s = _text(o, key);
  if (!uuidV7.hasMatch(s)) throw Problem.contract;
  return s;
}

int _revision(_Json o, String key) {
  final n = o[key];
  if (n is! int || n < 1) throw Problem.contract;
  return n;
}

DateTime _expiry(_Json o) {
  final time = DateTime.tryParse(_text(o, 'access_token_expires_at'));
  if (time == null || !time.isUtc) throw Problem.contract;
  if (!time.isAfter(DateTime.now())) throw Problem.expired;
  return time;
}

String _idempotencyKey() {
  final random = Random.secure();
  return List.generate(
    24,
    (_) => random.nextInt(256).toRadixString(16).padLeft(2, '0'),
  ).join();
}

/// Only the configured gateway can receive credentials. Never follow a
/// redirect or forward a workspace, account or service header from the UI.
abstract class GatewayTransport {
  GatewayTransport(String origin) : _client = _configure(origin);

  static Dio? _configure(String origin) {
    final uri = Uri.tryParse(origin);
    if (uri == null ||
        !uri.hasAuthority ||
        uri.host.isEmpty ||
        uri.userInfo.isNotEmpty ||
        uri.hasQuery ||
        uri.hasFragment ||
        !{'', '/'}.contains(uri.path)) {
      return null;
    }
    final loopback =
        kDebugMode &&
        uri.scheme == 'http' &&
        {'localhost', '127.0.0.1', '::1', '10.0.2.2'}.contains(uri.host);
    if (!loopback && uri.scheme != 'https') return null;
    return Dio(
      BaseOptions(
        baseUrl: uri.origin,
        connectTimeout: const Duration(seconds: 10),
        sendTimeout: const Duration(seconds: 20),
        receiveTimeout: const Duration(seconds: 20),
        followRedirects: false,
        validateStatus: (_) => true,
        responseType: ResponseType.json,
      ),
    );
  }

  final Dio? _client;
  static const _po = '/api/v1/property-operations';

  void close() => _client?.close(force: true);

  @protected
  Future<Map<String, dynamic>> sendRequest(
    String path, {
    String method = 'POST',
    Map<String, dynamic>? body,
    String? bearer,
    String? key,
    String? after,
    int? offset,
    Map<String, Object?>? filters,
    int? version,
    bool paginated = false,
    String? missingHandoverFor,
    String? missingRoomFor,
    String? missingTitleFor,
    bool allowMissingCompanyReview = false,
    bool allowMissingStayRules = false,
    String? canonicalProperty,
    bool requireCanonicalHeader = false,
    int? requiredStatus,
    Problem? authError,
  }) async {
    if (!path.startsWith('/api/v1/') || path.contains('\\')) {
      throw Problem.invalid;
    }
    final client = _client;
    if (client == null) throw Problem.configuration;
    try {
      final response = await client.request<dynamic>(
        path,
        data: body,
        queryParameters: {'after': ?after, 'offset': ?offset, ...?filters},
        options: Options(
          method: method,
          headers: {
            'Accept': 'application/json',
            if (bearer != null) 'Authorization': 'Bearer $bearer',
            'Idempotency-Key': ?key,
            if (version != null) 'If-Match': '"$version"',
          },
        ),
      );
      final status = response.statusCode ?? 0;
      if (path == '$_po/auth/logout' || path == '$_po/auth/link') {
        if (status == 204) return {};
        if (status >= 200 && status < 300) throw Problem.contract;
      }
      if (status < 200 || status >= 300) {
        final data = response.data;
        final err = data is _Json ? data['error'] : null;
        final code = err is _Json ? err['code'] : null;
        if (allowMissingStayRules &&
            status == 404 &&
            method == 'GET' &&
            code == 'SHORTLET_NOT_CONFIGURED' &&
            path.endsWith('/shortlet/settings')) {
          return {};
        }
        if (missingTitleFor != null &&
            uuidV7.hasMatch(missingTitleFor) &&
            status == 404 &&
            method == 'GET' &&
            code == 'OWNERSHIP_TRANSFER_NOT_FOUND' &&
            path ==
                '/api/v1/owner/properties/$missingTitleFor/ownership-transfer') {
          return {'_absent': true};
        }
        if (missingRoomFor != null &&
            uuidV7.hasMatch(missingRoomFor) &&
            status == 404 &&
            method == 'GET' &&
            code == 'DATA_ROOM_NOT_FOUND' &&
            path == '$_saleRoot/$missingRoomFor/data-room') {
          return {'_absent': true};
        }
        if (missingHandoverFor != null &&
            uuidV7.hasMatch(missingHandoverFor) &&
            status == 404 &&
            method == 'GET' &&
            code == 'RESOURCE_NOT_FOUND' &&
            path == '/api/v1/business/staff/$missingHandoverFor/handover') {
          return {};
        }
        if (allowMissingCompanyReview &&
            status == 404 &&
            code == 'RESOURCE_NOT_FOUND' &&
            path == '/api/v1/business/organisation/verification' &&
            method == 'GET') {
          return {};
        }
        if (status == 404 && code == 'PROJECT_PHOTO_NOT_FOUND') {
          throw Problem.projectPhoto;
        }
        if (status == 404 &&
            method == 'GET' &&
            path.endsWith('/handover/aftercare') &&
            (code == 'PROJECT_NOT_FOUND' || code == 'RESOURCE_NOT_FOUND')) {
          throw Problem.projectCare;
        }
        if (code == 'AGREEMENT_NOT_STARTED') throw Problem.leaseFuture;
        if (code == 'INITIAL_RENT_UNPAID') throw Problem.firstRent;
        if (code == 'DEPOSIT_NOT_FUNDED') throw Problem.depositMissing;
        if (code == 'PAYMENTS_RECEIVED') throw Problem.fundsReceived;
        if (code == 'OBLIGATION_PARTLY_PAID') throw Problem.partPaid;
        if (code == 'RENT_CHANGE_EXPLANATION_REQUIRED') {
          throw Problem.rentChange;
        }
        if (code == 'TERM_NOT_WHOLE_CYCLES') throw Problem.rentCycle;
        if (code == 'TERMINATION_REQUIRED') throw Problem.termination;
        if (code == 'KEYS_OUTSTANDING') throw Problem.accessDue;
        if (code == 'MOVE_OUT_CHECKLIST_REQUIRED') {
          throw Problem.inspectionRequired;
        }
        if (code == 'DEPOSIT_SETTLEMENT_PENDING') throw Problem.depositPending;
        if (code == 'TENANT_ACK_EVIDENCE_REQUIRED') throw Problem.ackMissing;
        if (code == 'PUBLICATION_PROOF_REQUIRED') throw Problem.offerProof;
        if (code == 'OFFER_INCOMPLETE') throw Problem.incompleteOffer;
        if (code == 'PROPERTY_NOT_AVAILABLE') throw Problem.placeTaken;
        if (code == 'MEDIA_NOT_READY') throw Problem.scanning;
        if (code == 'MEDIA_NOT_USABLE') throw Problem.offerMedia;
        if (code == 'SIGNED_REPORT') throw Problem.signedReport;
        if (code == 'REPLACEMENT_REQUIRED') throw Problem.replacementRequired;
        if (code == 'ACCESS_NOT_ALLOWED') throw Problem.noCustomerAccess;
        if (code == 'DOCUMENT_NOT_READY') throw Problem.documentPending;
        if (code == 'EVIDENCE_NOT_READY') throw Problem.scanning;
        if (code == 'INVALID_RECOVERY') throw Problem.recoveryEnded;
        if (code == 'INVITATION_UNAVAILABLE') throw Problem.invitation;
        if (code == 'STEP_UP_METHOD_UNAVAILABLE') {
          throw Problem.methodUnavailable;
        }
        if (code == 'REQUEST_ALREADY_OPEN') {
          throw Problem.openPrivacy;
        }
        if (code == 'NO_CONSENT_REQUIRED') throw Problem.noConsent;
        if (code == 'OWNERSHIP_SHARES_EXCEED_TOTAL') throw Problem.excessShare;
        if (code == 'CANNOT_INVITE_SELF') throw Problem.selfInvite;
        if (code == 'TRANSFER_INVITATION_EXPIRED') {
          throw Problem.transferExpired;
        }
        if (code == 'STEP_UP_REQUIRED') throw Problem.stepUp;
        if (code == 'SESSION_REVOKED' ||
            code == 'ACCOUNT_SUSPENDED' ||
            code == 'MEMBERSHIP_REVOKED') {
          throw Problem.revoked;
        }
        if (status == 429) throw Problem.limited;
        if (status == 401) throw authError ?? Problem.expired;
        if (status == 403 || status == 404) throw authError ?? Problem.denied;
        if (code == 'OUTCOME_NOT_RECORDED') throw Problem.outcomeMissing;
        if (status == 409 || status == 412) {
          throw authError == Problem.linking
              ? Problem.linking
              : Problem.conflict;
        }
        if (status == 400 || status == 422) throw authError ?? Problem.invalid;
        throw Problem.unavailable;
      }
      if (requiredStatus != null && status != requiredStatus) {
        throw Problem.contract;
      }
      if (status == 204) return {};
      if (paginated) {
        if (canonicalProperty != null) {
          final values = response.headers['x-canonical-property-id'];
          if (values == null ||
              values.length != 1 ||
              values.single != canonicalProperty) {
            throw Problem.contract;
          }
        }
        return _object(response.data);
      }
      final data = _object(_object(response.data)['data']);
      if (canonicalProperty != null) {
        final values = response.headers['x-canonical-property-id'];
        if (values == null
            ? requireCanonicalHeader || _id(data, 'id') != canonicalProperty
            : values.length != 1 || values.single != canonicalProperty) {
          throw Problem.contract;
        }
      }
      return data;
    } on DioException catch (e) {
      if (e.type == DioExceptionType.badCertificate) throw Problem.unavailable;
      throw Problem.network;
    } on FormatException {
      throw Problem.contract;
    }
  }

  @protected
  Session decodeSession(Map<String, dynamic> result) {
    if (result['token_type'] != 'Bearer') throw Problem.contract;
    return Session(
      accountId: _id(result, 'account_id'),
      id: _id(result, 'session_id'),
      accessToken: _text(result, 'access_token'),
      refreshToken: _text(result, 'refresh_token'),
      expiresAt: _expiry(result),
    );
  }
}

class Gateway extends GatewayTransport
    implements PortalApi, BusinessInventoryApi {
  Gateway(super.origin);
  static const _po = GatewayTransport._po;
  static const _methods = {'TOTP', 'SMS', 'EMAIL', 'RECOVERY_CODE'};
  late final _request = sendRequest;

  Future<Map<String, dynamic>> canonicalAuth(
    AccountAction action,
    Map<String, Object?> data,
  ) async {
    final allowed = switch (action) {
      AccountAction.register => const {'email', 'phone', 'display_name'},
      AccountAction.login => const {'email', 'phone'},
      AccountAction.verify => const {'challenge_id', 'code'},
      AccountAction.sendFactor => const {'mfa_token', 'method'},
      AccountAction.verifyFactor => const {'mfa_token', 'method', 'code'},
      AccountAction.confirmEmail => const {
        'setup_token',
        'challenge_id',
        'code',
      },
      AccountAction.confirmAuthenticator => const {'setup_token', 'code'},
      AccountAction.companyDecision => const {
        'setup_token',
        'decision',
        'mfa_token',
        'method',
        'code',
      },
      AccountAction.sendEmail ||
      AccountAction.startAuthenticator ||
      AccountAction.startCompanyProof ||
      AccountAction.completeSetup => const {'setup_token'},
    };
    if (data.isEmpty ||
        !allowed.containsAll(data.keys) ||
        data.values.any((v) => v is! String || v.isEmpty) ||
        action == AccountAction.login && data.length != 1) {
      throw Problem.invalid;
    }
    return _request(
      '$_po/auth/${action.path}',
      body: data,
      authError: Problem.challenge,
    );
  }

  String newIntent() => _idempotencyKey();

  Future<String> _ownerBearer(Session scope) async {
    if (scope.workspaceId != null) throw Problem.denied;
    final grant = await _request(
      '$_po/auth/origin-access',
      bearer: scope.accessToken,
      body: {'origin': 'OWNER'},
    );
    return _text(grant, 'access_token');
  }

  Future<Map<String, dynamic>> ownerContactInformation(Session session) async =>
      _request(
        '/api/v1/owner/me',
        method: 'GET',
        bearer: await _ownerBearer(session),
      );

  Future<Map<String, dynamic>> startContactChange(
    Session session,
    ContactKind kind,
    String value,
  ) => _request(
    '$_po/auth/${kind.name}/start',
    bearer: session.accessToken,
    body: {kind.name: value},
  );

  Future<bool> confirmContactChange(
    Session session,
    ContactKind kind,
    String challenge,
    String code,
  ) async {
    await _request(
      '$_po/auth/${kind.name}/confirm',
      bearer: session.accessToken,
      body: {'challenge_id': challenge, 'code': code},
    );
    return true;
  }

  Future<({String id, String hint, DateTime expiry})> requestAccountCode(
    Session s,
    String method,
  ) async {
    if (s.workspaceId != null || !['EMAIL', 'SMS'].contains(method)) {
      throw Problem.invalid;
    }
    final result = await _request(
      '$_po/auth/step-up/challenge',
      bearer: s.accessToken,
      body: {'method': method},
    );
    if (result['channel'] != method) throw Problem.contract;
    final expiry = DateTime.parse(_text(result, 'expires_at'));
    if (!expiry.isAfter(DateTime.now())) throw Problem.invalid;
    return (
      id: _id(result, 'challenge_id'),
      hint: _optional(result, 'destination_hint'),
      expiry: expiry,
    );
  }

  Future<bool> confirmAccountProof(
    Session session,
    String method,
    String code, {
    String? challenge,
  }) async {
    final remote = method == 'EMAIL' || method == 'SMS';
    if (session.workspaceId != null) throw Problem.invalid;
    if (remote
        ? (challenge == null ||
              !uuidV7.hasMatch(challenge) ||
              !RegExp(r'^[0-9]{6}$').hasMatch(code))
        : challenge != null || !['TOTP', 'RECOVERY_CODE'].contains(method)) {
      throw Problem.invalid;
    }
    final data = await _request(
      '$_po/auth/step-up',
      bearer: session.accessToken,
      body: {'method': method, 'code': code, 'challenge_id': ?challenge},
    );
    return data['verified'] == true;
  }

  Future<Map<String, dynamic>> notificationPreferences(Session session) async =>
      _request(
        '/api/v1/notifications/preferences',
        method: 'GET',
        bearer: await _ownerBearer(session),
      );

  Future<Map<String, dynamic>> saveNotificationPreferences(
    Session session,
    List<Map<String, dynamic>> preferences,
    Map<String, dynamic>? quietHours,
  ) async {
    final bearer = await _ownerBearer(session);
    await _request(
      '/api/v1/notifications/preferences',
      method: 'PUT',
      bearer: bearer,
      body: {'preferences': preferences, 'quiet_hours': quietHours},
    );
    return _request(
      '/api/v1/notifications/preferences',
      method: 'GET',
      bearer: bearer,
    );
  }

  OwnerRecord _ownerRecord(_Json data) => OwnerRecord(
    _id(data, 'id'),
    _text(data, 'title'),
    _text(data, 'status'),
    _text(data, 'property_type'),
    _text(data, 'category'),
    version: data['version'] == null ? null : _revision(data, 'version'),
  );

  Future<({List<OwnerRecord> items, String? cursor})> ownerProperties(
    Session scope, {
    String? cursor,
    String? status,
  }) async {
    final result = await _request(
      '/api/v1/owner/properties',
      method: 'GET',
      bearer: await _ownerBearer(scope),
      filters: {'cursor': ?cursor, 'status': ?status, 'limit': 20},
      paginated: true,
    );
    final page = _object(result['page']);
    final items = result['data'];
    final next = page['next_cursor'];
    if (items is! List ||
        items.length > 20 ||
        (next != null && next is! String)) {
      throw Problem.contract;
    }
    return (
      items: items.map((item) => _ownerRecord(_object(item))).toList(),
      cursor: page['has_more'] == true ? next as String? : null,
    );
  }

  Future<OwnerRecord> createOwnerProperty(
    Session scope,
    Map<String, Object?> draft,
    String intent,
  ) async => _ownerRecord(
    await _request(
      '/api/v1/owner/properties',
      bearer: await _ownerBearer(scope),
      body: draft,
      key: intent,
    ),
  );

  Session readCanonicalSession(Map<String, dynamic> result) =>
      decodeSession(result);

  Future<Session> restoreCanonical(String refreshToken) async => decodeSession(
    await _request('$_po/auth/refresh', body: {'refresh_token': refreshToken}),
  );

  Future<List<WorkspaceSource>> workspaceSources(Session session) async {
    final response = await _request(
      '$_po/workspaces/origins',
      method: 'GET',
      bearer: session.accessToken,
    );
    final items = response['items'];
    if (items is! List) throw Problem.contract;
    return items.map((item) {
      final row = _object(item);
      final source = Origin.values
          .where((value) => value.code == row['origin'])
          .firstOrNull;
      final verified = row['verified'];
      if (source == null || verified is! bool) throw Problem.contract;
      return WorkspaceSource(
        origin: source,
        name: _text(row, 'name'),
        role: _text(row, 'role'),
        verified: verified,
        organisationId: row['organisation_id'] == null
            ? null
            : _id(row, 'organisation_id'),
        workspaceId: row['workspace_id'] == null
            ? null
            : _id(row, 'workspace_id'),
      );
    }).toList();
  }

  Future<Workspace> adoptOrigin(Session session, WorkspaceSource source) async {
    final result = await _request(
      '$_po/workspaces/import-origin',
      bearer: session.accessToken,
      body: {
        'origin': source.origin.code,
        'organisation_id': ?source.organisationId,
      },
    );
    return _workspace(result);
  }

  Future<void> acceptCanonicalInvitation(Session session, String token) async {
    await _request(
      '$_po/auth/invitations/accept',
      bearer: session.accessToken,
      body: {'invitation_token': token},
    );
  }

  Future<void> createCanonicalCompany(
    Session session,
    String name,
    String intent,
  ) async {
    final result = await _request(
      '$_po/companies',
      bearer: session.accessToken,
      body: {'name': name},
      key: intent,
    );
    _id(result, 'organisation_id');
  }

  @override
  Future<Session> refresh(Session session) async {
    final result = await _request(
      '$_po/auth/refresh',
      body: {'refresh_token': session.refreshToken},
    );
    final renewed = decodeSession(result);
    if (renewed.accountId != session.accountId ||
        renewed.refreshToken == session.refreshToken) {
      throw Problem.contract;
    }
    final id = session.workspaceId;
    if (id == null) return renewed;
    // Refresh issues an account bearer. Acquire a new scoped one and compare
    // the membership revision before replaying the interrupted read.
    final selected = await switchTo(renewed, id);
    if (selected.workspace.membershipVersion != session.membershipVersion) {
      throw Problem.revoked;
    }
    return selected.session;
  }

  @override
  Future<void> logout(Session session) async {
    await _request('$_po/auth/logout', bearer: session.accessToken);
  }

  Future<List<T>> _pages<T>(
    String path,
    Session session,
    T Function(_Json) parse,
  ) async {
    final items = <T>[];
    String? cursor;
    do {
      final data = await _request(
        path,
        method: 'GET',
        bearer: session.accessToken,
        after: cursor,
      );
      final values = data['items'];
      if (values is! List || values.length > 50) throw Problem.contract;
      for (final item in values) {
        items.add(parse(_object(item)));
      }
      if (data['next_cursor'] == null) break;
      final after = _id(data, 'next_cursor');
      if (values.isEmpty ||
          _id(_object(values.last), 'id') != after ||
          cursor != null && after.compareTo(cursor) <= 0) {
        throw Problem.contract;
      }
      cursor = after;
    } while (true);
    return items;
  }

  Workspace _workspace(_Json raw) {
    if ((raw['status'] ?? 'ACTIVE') != 'ACTIVE' ||
        (raw['verification'] ?? 'VERIFIED') != 'VERIFIED') {
      throw Problem.revoked;
    }
    final kind = switch (_text(raw, 'kind')) {
      'INDIVIDUAL' => WorkspaceKind.individual,
      'BUSINESS' => WorkspaceKind.business,
      _ => throw Problem.contract,
    };
    final role = _text(raw, 'role');
    if (!{'OWNER', 'REPRESENTATIVE', 'STAFF'}.contains(role)) {
      throw Problem.contract;
    }
    // The canonical list and switch only return ACTIVE memberships of
    // VERIFIED legal parties. A role is never converted to an action grant.
    return Workspace(
      id: _id(raw, 'id'),
      title: _text(raw, 'name'),
      kind: kind,
      role: role,
      status: 'ACTIVE',
      verification: 'VERIFIED',
      membershipVersion: _revision(raw, 'membership_version'),
    );
  }

  @override
  Future<AccountStatus> account(Session session) async {
    final data = await _request(
      '$_po/account',
      method: 'GET',
      bearer: session.accessToken,
    );
    final linked = data['origins'];
    if (_id(data, 'id') != session.accountId || linked is! List) {
      throw Problem.contract;
    }
    if (data['state'] != 'ACTIVE') throw Problem.revoked;
    final origins = <Origin>{};
    for (final value in linked) {
      final match = Origin.values.where((o) => o.code == value).firstOrNull;
      if (match == null || !origins.add(match)) throw Problem.contract;
    }
    return AccountStatus(_revision(data, 'version'), origins);
  }

  @override
  Future<List<Workspace>> workspaces(Session session) =>
      _pages('$_po/workspaces', session, _workspace);

  @override
  Future<Selection> switchTo(Session session, String id) async {
    if (!uuidV7.hasMatch(id)) throw Problem.invalid;
    final data = await _request(
      '$_po/workspaces/$id/switch',
      bearer: session.accessToken,
    );
    final workspace = _workspace(_object(data['workspace']));
    if (workspace.id != id || _id(data, 'session_id') != session.id) {
      throw Problem.contract;
    }
    return Selection(
      workspace,
      Session(
        accountId: session.accountId,
        id: session.id,
        accessToken: _text(data, 'access_token'),
        expiresAt: _expiry(data),
        refreshToken: session.refreshToken,
        workspaceId: id,
        membershipVersion: workspace.membershipVersion,
      ),
    );
  }

  PropertySummary _property(_Json data) {
    final state = _text(data, 'state');
    if (!{'VERIFIED', 'DRAFT'}.contains(state)) throw Problem.contract;
    return PropertySummary(_id(data, 'id'), state, _revision(data, 'version'));
  }

  @override
  Future<List<PropertySummary>> properties(Session session) {
    final workspace = session.workspaceId;
    if (workspace == null || !uuidV7.hasMatch(workspace)) throw Problem.denied;
    return _pages('$_po/workspaces/$workspace/properties', session, _property);
  }

  @override
  Future<PropertySummary> importProperty(
    Session session,
    Origin origin,
    String sourceId,
  ) async {
    final workspace = session.workspaceId;
    if (workspace == null || !uuidV7.hasMatch(workspace)) throw Problem.denied;
    if (!uuidV7.hasMatch(sourceId)) throw Problem.invalid;
    final result = await _request(
      '$_po/workspaces/$workspace/properties/import-origin',
      bearer: session.accessToken,
      body: {'origin': origin.code, 'source_property_id': sourceId},
    );
    return _property(result);
  }

  @override
  Future<PropertySummary> property(Session session, String id) async {
    if (session.workspaceId == null || !uuidV7.hasMatch(id)) {
      throw Problem.denied;
    }
    final item = _property(
      await _request(
        '$_po/properties/$id',
        method: 'GET',
        bearer: session.accessToken,
      ),
    );
    if (item.id != id) throw Problem.contract;
    return item;
  }

  @override
  Future<PropertyDetails> details(
    Session session,
    WorkspaceKind kind,
    String id,
  ) async {
    if (session.workspaceId == null || !uuidV7.hasMatch(id)) {
      throw Problem.denied;
    }
    final personal = kind == WorkspaceKind.individual;
    final feature = personal ? 'personal' : 'business';
    final data = await _request(
      '$_po/$feature/properties/$id',
      method: 'GET',
      bearer: session.accessToken,
      canonicalProperty: id,
    );
    if (!personal && data['kind'] != 'PROPERTY') {
      throw Problem.contract;
    }
    return PropertyDetails(
      id: id,
      kind: kind,
      sourceId: _id(data, 'id'),
      title: _text(data, personal ? 'title' : 'name'),
      status: _text(data, personal ? 'status' : 'state'),
      timezone: _text(data, 'timezone'),
      version: _revision(data, 'version'),
      category: personal ? _text(data, 'category') : null,
      propertyType: personal ? _text(data, 'property_type') : null,
      verification: personal
          ? null
          : _text(_object(data['verification']), 'status'),
    );
  }

  @override
  Future<InventoryPage> inventory(
    Session session,
    PropertyDetails property, {
    required int offset,
  }) async {
    final workspace = session.workspaceId;
    if (workspace == null ||
        !uuidV7.hasMatch(workspace) ||
        property.kind != WorkspaceKind.business) {
      throw Problem.denied;
    }
    final id = property.id;
    final source = property.sourceId;
    if (!uuidV7.hasMatch(id) ||
        source == null ||
        !uuidV7.hasMatch(source) ||
        !InventoryPage.validOffset(offset)) {
      throw Problem.invalid;
    }
    final data = await _request(
      '$_po/business/inventory-nodes/$id/hierarchy',
      method: 'GET',
      bearer: session.accessToken,
      canonicalProperty: id,
      requireCanonicalHeader: true,
      requiredStatus: 200,
      offset: offset,
    );
    final items = data['items'];
    if (_id(data, 'root_id') != source ||
        _revision(data, 'limit') != InventoryPage.size ||
        data['offset'] is! int ||
        data['offset'] != offset ||
        items is! List ||
        items.length > InventoryPage.size) {
      throw Problem.contract;
    }
    final seen = <String>{};
    final nodes = <InventoryNode>[];
    for (final item in items) {
      final row = _object(item);
      final node = _id(row, 'id');
      final kind = _text(row, 'kind');
      final state = _text(row, 'state');
      final name = _text(row, 'name').trim();
      final parent = row['parent_id'] == null ? null : _id(row, 'parent_id');
      final roomType = row['room_type_id'] == null
          ? null
          : _id(row, 'room_type_id');
      _revision(row, 'version');
      if (!seen.add(node) ||
          parent == node ||
          roomType == node ||
          name.runes.length > 200 ||
          (node == source) != (kind == 'PROPERTY') ||
          !const {
            'PORTFOLIO',
            'DEVELOPMENT',
            'DEVELOPMENT_PHASE',
            'PARCEL',
            'PROPERTY',
            'BUILDING',
            'BLOCK',
            'FLOOR',
            'UNIT',
            'ROOM_TYPE',
            'ROOM',
            'FACILITY',
            'COMMON_AREA',
            'ASSET',
          }.contains(kind) ||
          !const {
            'DRAFT',
            'ACTIVE',
            'INACTIVE',
            'ARCHIVED',
            'RETIRED',
          }.contains(state)) {
        throw Problem.contract;
      }
      nodes.add(
        InventoryNode(
          node,
          name,
          kind,
          state,
          parentId: parent,
          roomTypeId: roomType,
        ),
      );
    }
    return InventoryPage(id, offset, nodes);
  }

  Future<Workspace> importWorkspace(Session session, Origin origin) async {
    final data = await _request(
      '$_po/workspaces/import-origin',
      bearer: session.accessToken,
      body: {'origin': origin.code},
    );
    return _workspace(data);
  }
}
