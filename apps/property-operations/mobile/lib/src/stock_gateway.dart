part of 'gateway.dart';

enum StockGroup {
  summary('Inventory summary', 'summary', ''),
  units('Units', 'units', 'UNIT'),
  facilities('Facilities', 'facilities', 'FACILITY'),
  rooms('Rooms', 'rooms', 'ROOM'),
  types('Room types', 'room-types', 'ROOM_TYPE');

  const StockGroup(this.title, this.path, this.kind);
  final String title, path, kind;
}

class StockReport {
  const StockReport({
    this.visible,
    this.counts = const {},
    this.active = const {},
    this.states = const {},
    this.items = const [],
  });
  final int? visible;
  final Map<String, int> counts, active, states;
  final List<InventoryNode> items;
}

extension StockReads on Gateway {
  Future<StockReport> stock(
    Session session,
    PropertyDetails record,
    StockGroup group, {
    int offset = 0,
    String query = '',
    String state = '',
    String branch = '',
  }) async {
    final id = record.id, source = record.sourceId;
    final summary = group == StockGroup.summary;
    if (record.kind != WorkspaceKind.business ||
        !uuidV7.hasMatch(session.workspaceId ?? '') ||
        !uuidV7.hasMatch(id) ||
        source == null ||
        !uuidV7.hasMatch(source)) {
      throw Problem.denied;
    }
    if (!InventoryPage.validOffset(offset) ||
        utf8.encode(query).length > 200 ||
        !const {
          '',
          'ACTIVE',
          'DRAFT',
          'INACTIVE',
          'ARCHIVED',
          'RETIRED',
        }.contains(state) ||
        branch.isNotEmpty && !uuidV7.hasMatch(branch) ||
        summary &&
            (offset != 0 ||
                query.isNotEmpty ||
                state.isNotEmpty ||
                branch.isNotEmpty)) {
      throw Problem.invalid;
    }
    const root = '${Gateway._po}/business';
    final data = await _request(
      summary
          ? '$root/inventory-nodes/$id/summary'
          : '$root/properties/$id/${group.path}',
      method: 'GET',
      bearer: session.accessToken,
      canonicalProperty: id,
      requireCanonicalHeader: true,
      requiredStatus: 200,
      filters: summary
          ? null
          : {
              'limit': InventoryPage.size,
              'offset': offset,
              if (query.isNotEmpty) 'q': query,
              if (state.isNotEmpty) 'state': state,
              if (branch.isNotEmpty) 'branch_id': branch,
            },
    );
    if (summary) {
      final total = data['visible_count'];
      if (_id(data, 'root_id') != source ||
          total is! int ||
          total < 0 ||
          total > 10000) {
        throw Problem.contract;
      }
      Map<String, int> counts(String field) => _object(data[field]).map((k, v) {
        if (!RegExp(r'^[A-Z_]{1,60}$').hasMatch(k) ||
            v is! int ||
            v < 0 ||
            v > total) {
          throw Problem.contract;
        }
        return MapEntry(k, v);
      });
      final kinds = counts('counts_by_kind'),
          active = counts('active_counts_by_kind'),
          states = counts('counts_by_state');
      int sum(Map<String, int> c) => c.values.fold(0, (a, b) => a + b);
      if (sum(kinds) != total ||
          sum(states) != total ||
          sum(active) != (states['ACTIVE'] ?? 0) ||
          active.keys.any((k) => active[k]! > (kinds[k] ?? 0))) {
        throw Problem.contract;
      }
      return StockReport(
        visible: total,
        counts: kinds,
        active: active,
        states: states,
      );
    }
    final rows = data['items'], seen = <String>{};
    if (data['limit'] != InventoryPage.size ||
        data['offset'] != offset ||
        rows is! List ||
        rows.length > InventoryPage.size) {
      throw Problem.contract;
    }
    return StockReport(
      items: rows.map((raw) {
        final v = _object(raw), node = _id(v, 'id'), status = _text(v, 'state');
        if (!seen.add(node) ||
            v['kind'] != group.kind ||
            state.isNotEmpty && status != state ||
            branch.isNotEmpty && v['branch_id'] != branch ||
            v['property_id'] != null && v['property_id'] != source) {
          throw Problem.contract;
        }
        _revision(v, 'version');
        return InventoryNode(node, _text(v, 'name'), group.kind, status);
      }).toList(),
    );
  }
}
