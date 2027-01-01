part of 'gateway.dart';

const stockStates = ['DRAFT', 'ACTIVE', 'INACTIVE', 'ARCHIVED', 'RETIRED'];
const stockNumbers = [
  'floor_number',
  'latitude',
  'longitude',
  'length_mm',
  'width_mm',
  'height_mm',
  'beds',
  'capacity',
];
final _stockCode = RegExp(r'^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$');
List<String> stockFields(String k) => [
  'classification',
  if (['PROPERTY', 'PARCEL', 'DEVELOPMENT'].contains(k)) ...[
    'address',
    'city',
    'jurisdiction',
    'latitude',
    'longitude',
  ],
  if (k == 'PARCEL') ...['survey_reference', 'cadastral_reference'],
  if (k == 'FLOOR') 'floor_number',
  if (k == 'ASSET') ...[
    'manufacturer',
    'model',
    'serial',
    'warranty_reference',
    'length_mm',
    'width_mm',
    'height_mm',
  ] else ...[
    'area_square_metres',
    'capacity',
    'layout',
  ],
  if (['ROOM', 'ROOM_TYPE', 'UNIT'].contains(k)) 'beds',
];

String stockCap(String k, {bool write = false}) =>
    '${inventoryTypes[k]!["capability"]}:${write ? "write" : "read"}';
bool stockNested(String k, String target) =>
    inventoryTypes[k]!['nested'] != '' &&
    target == (k == 'DEVELOPMENT_PHASE' ? 'DEVELOPMENT' : 'PROPERTY');
bool stockParent(String k, String target) =>
    inventoryTypes[k]!['parents'].contains(target) ||
    target == 'PORTFOLIO' && inventoryTypes[k]!['member'] == true;

extension InventoryRights on MemberAuthority {
  bool inventoryAllows(String cap, {StockNode? node, String? branch}) {
    final scoped = node != null || branch != null;
    final matches = grants.where(
      (g) =>
          g['capability'] == cap &&
          (!scoped ||
              g['scope_kind'] == (node?.kind ?? 'BRANCH') &&
                  g['scope_id'] == (node?.id ?? branch) ||
              g['inherit'] == true &&
                  (g['scope_kind'] == 'COMPANY' && g['scope_id'] == org ||
                      g['scope_kind'] == 'BRANCH' &&
                          g['scope_id'] == node?.branch ||
                      g['scope_kind'] == 'PROPERTY' &&
                          g['scope_id'] == node?.property)),
    );
    return matches.any((g) => !g['deny'] && g['amount_limit_minor'] == null) &&
        !matches.any(
          (g) =>
              g['deny'] &&
              (scoped ||
                  g['scope_kind'] == 'COMPANY' &&
                      g['scope_id'] == org &&
                      g['inherit'] == true),
        );
  }

  List<String> get inventoryGroups =>
      inventoryTypes.keys.where((k) => inventoryAllows(stockCap(k))).toList();
}

class StockNode {
  StockNode(Map<String, dynamic> row, this.kind, this.org)
    : id = _id(row, 'id'),
      branch = _id(row, 'branch_id'),
      version = _revision(row, 'version'),
      name = _text(row, 'name'),
      code = _text(row, 'code'),
      state = _text(row, 'state'),
      zone = _text(row, 'timezone'),
      currency = _currency(row),
      attributes = _object(row['attributes']),
      verification = _text(_object(row['verification']), 'status'),
      parents = _leaseList(row['parents'] ?? []) {
    if (!inventoryTypes.containsKey(kind) ||
        row['organisation_id'] != org ||
        row['kind'] != kind ||
        !stockStates.contains(state) ||
        !_stockCode.hasMatch(code)) {
      throw Problem.contract;
    }
    _revision(row, 'tree_version');
    if (row['property_id'] != null) property = _id(row, 'property_id');
    if (row['room_type_id'] != null) roomType = _id(row, 'room_type_id');
    for (final edge in parents) {
      _id(edge, 'edge_id');
      _id(edge, 'parent_id');
      _text(edge, 'relation');
    }
  }
  final String id,
      org,
      kind,
      branch,
      name,
      code,
      state,
      currency,
      zone,
      verification;
  final int version;
  String? property, roomType;
  final Map<String, dynamic> attributes;
  final List<Map<String, dynamic>> parents;
  bool get editable => !['RETIRED', 'ARCHIVED'].contains(state);
  bool linked(String target, String relation) =>
      parents.any((e) => e['parent_id'] == target && e['relation'] == relation);
}

String _stockPath(String k, {String? owner}) {
  final group = inventoryTypes[k];
  if (group == null ||
      owner != null && (!uuidV7.hasMatch(owner) || group['nested'] == '')) {
    throw Problem.invalid;
  }
  final target = k == 'DEVELOPMENT_PHASE' ? 'developments' : 'properties';
  return '/api/v1/business/${owner == null ? group["path"] : "$target/$owner/${group["nested"]}"}';
}

extension InventoryGateway on Gateway {
  Future<List<StockNode>> stockIndex(
    Session account,
    Workspace w,
    String kind, {
    String? owner,
    String? state,
    String q = '',
    int offset = 0,
  }) async {
    if (!inventoryTypes.containsKey(kind) ||
        offset < 0 ||
        offset > 100000 ||
        utf8.encode(q).length > 200 ||
        state != null && !stockStates.contains(state)) {
      throw Problem.invalid;
    }
    final auth = await _authorityAccess(account, w);
    if (!auth.me.inventoryAllows(stockCap(kind))) throw Problem.denied;
    final data = await _request(
      _stockPath(kind, owner: owner),
      method: 'GET',
      bearer: auth.bearer,
      filters: {'limit': 20, 'offset': offset, 'q': q, 'state': ?state},
    );
    final rows = _leaseList(data['items']);
    if (data['limit'] != 20 || data['offset'] != offset || rows.length > 20) {
      throw Problem.contract;
    }
    return rows.map((row) {
      final n = StockNode(row, kind, auth.me.org);
      if (state != null && state != n.state ||
          owner != null &&
              (kind == 'DEVELOPMENT_PHASE'
                  ? !n.linked(owner, 'CONTAINS')
                  : n.property != owner)) {
        throw Problem.contract;
      }
      return n;
    }).toList();
  }

  Future<StockNode> _stockGet(
    ({String bearer, MemberAuthority me}) auth,
    String kind,
    String id,
  ) async {
    if (!inventoryTypes.containsKey(kind) || !uuidV7.hasMatch(id)) {
      throw Problem.invalid;
    }
    if (!auth.me.inventoryAllows(stockCap(kind))) throw Problem.denied;
    final row = StockNode(
      await _request(
        '${_stockPath(kind)}/$id',
        bearer: auth.bearer,
        method: 'GET',
      ),
      kind,
      auth.me.org,
    );
    if (row.id != id) throw Problem.contract;
    return row;
  }

  Future<StockNode> stockRecord(
    Session account,
    Workspace w,
    String kind,
    String id,
  ) async => _stockGet(await _authorityAccess(account, w), kind, id);

  Future<List<Map<String, dynamic>>> stockHistory(
    Session account,
    Workspace w,
    StockNode n,
    int offset,
  ) async {
    final auth = await _authorityAccess(account, w);
    if (n.org != auth.me.org || !auth.me.inventoryAllows('structure:read')) {
      throw Problem.denied;
    }
    if (offset < 0 || offset > 100000) throw Problem.invalid;
    await _stockGet(auth, n.kind, n.id);
    final data = await _request(
      '/api/v1/business/inventory-nodes/${n.id}/history',
      method: 'GET',
      bearer: auth.bearer,
      filters: {'offset': offset, 'limit': 20},
    );
    final rows = _leaseList(data['items']);
    if (data['limit'] != 20 || data['offset'] != offset || rows.length > 20) {
      throw Problem.contract;
    }
    for (final row in rows) {
      _id(row, 'id');
      _id(row, 'actor_id');
      _text(row, 'operation');
      if (DateTime.tryParse(_text(row, 'created_at')) == null) {
        throw Problem.contract;
      }
    }
    return rows;
  }

  Future<StockNode> saveStock(
    Session account,
    Workspace w,
    String k, {
    required String name,
    required String code,
    required String intent,
    String? branch,
    StockNode? parent,
    StockNode? before,
    StockNode? room,
    bool inside = false,
    String reason = '',
    String capacityCode = '',
    Map<String, dynamic> attributes = const {},
  }) async {
    if (!inventoryTypes.containsKey(k) ||
        !_stockCode.hasMatch(code) ||
        name.trim().isEmpty ||
        utf8.encode(name).length > 200 ||
        capacityCode.isNotEmpty && !_stockCode.hasMatch(capacityCode) ||
        attributes.keys.any((key) => !stockFields(k).contains(key)) ||
        attributes.containsKey('latitude') !=
            attributes.containsKey('longitude')) {
      throw Problem.invalid;
    }
    final auth = await _authorityAccess(account, w);
    if (!auth.me.inventoryAllows(stockCap(k))) throw Problem.denied;
    Future<StockNode> check(StockNode n) async {
      if (n.org != auth.me.org) throw Problem.denied;
      final row = await _stockGet(auth, n.kind, n.id);
      if (row.version != n.version || !row.editable) throw Problem.conflict;
      return row;
    }

    final write = stockCap(k, write: true);
    final body = <String, dynamic>{'name': name, 'code': code};
    var path = _stockPath(k);
    final membership =
        parent?.kind == 'PORTFOLIO' && inventoryTypes[k]!['member'] == true;
    if (before != null) {
      if (before.kind != k ||
          reason.trim().length < 3 ||
          utf8.encode(reason).length > 2000 ||
          parent != null ||
          branch != null) {
        throw Problem.invalid;
      }
      if (!auth.me.inventoryAllows(write, node: await check(before))) {
        throw Problem.denied;
      }
      body.addAll({'version': before.version, 'reason': reason});
      path += '/${before.id}';
    } else {
      if (parent != null) {
        if (branch != null || !stockParent(k, parent.kind)) {
          throw Problem.invalid;
        }
        if (!auth.me.inventoryAllows(write, node: await check(parent))) {
          throw Problem.denied;
        }
        if (inside) {
          if (!stockNested(k, parent.kind)) throw Problem.invalid;
          path = _stockPath(k, owner: parent.id);
        }
        if (membership) {
          body['portfolio_ids'] = [parent.id];
        } else {
          body['parent_id'] = parent.id;
        }
      } else {
        if (inventoryTypes[k]!['root'] != true ||
            branch == null ||
            !uuidV7.hasMatch(branch)) {
          throw Problem.invalid;
        }
        if (!auth.me.inventoryAllows(write, branch: branch)) {
          throw Problem.denied;
        }
        body['branch_id'] = branch;
      }
      if (room != null) {
        if (k != 'ROOM' ||
            room.kind != 'ROOM_TYPE' ||
            room.property == null ||
            (await check(room)).property !=
                (parent?.kind == 'PROPERTY' ? parent?.id : parent?.property)) {
          throw Problem.invalid;
        }
        body['room_type_id'] = room.id;
      }
      body['attributes'] = attributes;
      if (capacityCode.isNotEmpty) body['capacity_code'] = capacityCode;
    }
    final row = StockNode(
      await _request(
        path,
        bearer: auth.bearer,
        method: before == null ? 'POST' : 'PATCH',
        body: body,
        key: intent,
      ),
      k,
      auth.me.org,
    );
    if (row.name != name ||
        row.code != code ||
        row.branch != (before?.branch ?? parent?.branch ?? branch) ||
        before != null &&
            (row.id != before.id || row.version <= before.version) ||
        before == null && row.state != 'DRAFT' ||
        room != null && row.roomType != room.id ||
        parent != null &&
            !row.linked(parent.id, membership ? 'MEMBERSHIP' : 'CONTAINS')) {
      throw Problem.contract;
    }
    return row;
  }
}
