part of 'gateway.dart';

enum ReportKind {
  portfolio('PORTFOLIO'),
  financial('FINANCIAL'),
  occupancy('OCCUPANCY'),
  shortlet('SHORTLET'),
  maintenance('MAINTENANCE');

  const ReportKind(this.value);
  final String value;
}

class PortfolioFigures {
  PortfolioFigures(Map<String, dynamic> raw, String from, String to)
    : source = _text(raw, 'sources') {
    if (_day(raw, 'from') != from ||
        _day(raw, 'to') != to ||
        raw['property_id'] != null) {
      throw Problem.contract;
    }
    for (final name in [
      'properties',
      'rentable_units',
      'occupied_units',
      'active_tenancies',
      'open_maintenance',
      'open_disputes',
      'overdue_obligations',
      'occupancy_bps',
    ]) {
      final value = _integer(raw, name);
      if (value < 0) {
        throw Problem.contract;
      }
      counts[name] = value;
    }
    for (final name in [
      'rent_due',
      'rent_collected',
      'arrears',
      'deposits_held',
      'maintenance_spend',
      'professional_fees',
      'net_income',
    ]) {
      final values = _object(raw[name]);
      balances[name] = values.map((currency, value) {
        if (!RegExp(r'^[A-Z]{3}$').hasMatch(currency) || value is! int) {
          throw Problem.contract;
        }
        return MapEntry(currency, value);
      });
    }
  }
  final String source;
  final counts = <String, int>{};
  final balances = <String, Map<String, int>>{};
}

class SavedReport {
  SavedReport(Map<String, dynamic> raw)
    : id = _id(raw, 'id'),
      type = _text(raw, 'report_type'),
      status = _text(raw, 'status'),
      created = _text(raw, 'created_at'),
      from = _optional(raw, 'from'),
      to = _optional(raw, 'to'),
      failure = _optional(raw, 'failure_reason'),
      property = raw['property_id'] == null ? null : _id(raw, 'property_id'),
      _url = _optional(raw, 'download_url'),
      expires = DateTime.tryParse(_optional(raw, 'download_expires_at'));
  final String id, type, status, created, from, to, failure, _url;
  final String? property;
  final DateTime? expires;
  bool get available =>
      status == 'READY' &&
      _url.isNotEmpty &&
      expires?.isAfter(DateTime.now()) == true;
}

extension ReportsGateway on Gateway {
  static const _reports = '/api/v1/owner/reports';
  Future<PortfolioFigures> figures(
    Session account,
    String from,
    String to,
  ) async => PortfolioFigures(
    await _request(
      '$_reports/portfolio',
      method: 'GET',
      bearer: await _ownerBearer(account),
      filters: {'from': from, 'to': to},
    ),
    from,
    to,
  );

  Future<SavedReport> exportReport(
    Session account,
    String from,
    String to,
    ReportKind kind,
    String key,
  ) async {
    final report = SavedReport(
      await _request(
        '$_reports/export',
        body: {'from': from, 'to': to, 'report_type': kind.value},
        bearer: await _ownerBearer(account),
        key: key,
        requiredStatus: 202,
      ),
    );
    if (report.from != from ||
        report.to != to ||
        report.type != kind.value ||
        report.property != null) {
      throw Problem.contract;
    }
    return report;
  }

  Future<List<SavedReport>> savedReports(Session account) async {
    final data = await _request(
      _reports,
      method: 'GET',
      bearer: await _ownerBearer(account),
      paginated: true,
    );
    final items = data['data'];
    if (items is! List || _object(data['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return items.map((item) => SavedReport(_object(item))).toList();
  }

  Future<SavedReport> reportStatus(Session account, SavedReport report) async {
    final row = SavedReport(
      await _request(
        '$_reports/${report.id}',
        method: 'GET',
        bearer: await _ownerBearer(account),
      ),
    );
    if (row.id != report.id ||
        row.type != report.type ||
        row.property != report.property) {
      throw Problem.contract;
    }
    return row;
  }

  Future<Uint8List> reportFile(
    Session account,
    SavedReport report,
    CancelToken cancel,
  ) async {
    final current = await reportStatus(account, report);
    if (!current.available) {
      throw Problem.unavailable;
    }
    final bytes = await _privateDownload(
      current._url,
      cancel,
      32 * 1024 * 1024,
    );
    if (bytes.length < 5 || String.fromCharCodes(bytes.take(5)) != '%PDF-') {
      throw Problem.contract;
    }
    return bytes;
  }

  Future<Uint8List> _privateDownload(
    String address,
    CancelToken cancel,
    int maxBytes,
  ) async {
    final url = Uri.tryParse(address);
    const local = {'127.0.0.1', 'localhost', '::1'};
    if (url == null ||
        url.userInfo.isNotEmpty ||
        url.host.isEmpty ||
        url.hasFragment ||
        !(url.scheme == 'https' ||
            (kDebugMode &&
                url.scheme == 'http' &&
                local.contains(url.host) &&
                local.contains(Uri.parse(_client!.options.baseUrl).host)))) {
      throw Problem.contract;
    }
    final storage = Dio(
      BaseOptions(
        followRedirects: false,
        receiveTimeout: const Duration(seconds: 30),
        connectTimeout: const Duration(seconds: 10),
      ),
    );
    try {
      final response = await storage.getUri<ResponseBody>(
        url,
        options: Options(responseType: ResponseType.stream),
        cancelToken: cancel,
      );
      final stream = response.data;
      if (response.statusCode != 200 || stream == null) {
        throw Problem.contract;
      }
      final data = BytesBuilder(copy: false);
      await for (final part in stream.stream) {
        if (data.length + part.length > maxBytes) {
          throw Problem.invalid;
        }
        data.add(part);
      }
      final bytes = data.takeBytes();
      if (bytes.isEmpty) {
        throw Problem.contract;
      }
      return bytes;
    } on DioException {
      throw Problem.unavailable;
    } finally {
      storage.close(force: true);
    }
  }
}
