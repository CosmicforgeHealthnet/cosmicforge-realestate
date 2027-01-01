import 'dart:typed_data' show BytesBuilder;
import 'dart:io';
import 'package:crypto/crypto.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;
import 'package:image_picker/image_picker.dart';
import 'gateway.dart';
import 'generated.dart';

const limit = 15 * 1024 * 1024;
String fileType(Uint8List data) {
  bool starts(List<int> prefix) =>
      data.length >= prefix.length &&
      listEquals(data.sublist(0, prefix.length), prefix);
  if (starts([0xff, 0xd8, 0xff])) return 'image/jpeg';
  if (starts([137, 80, 78, 71, 13, 10, 26, 10])) return 'image/png';
  if (starts([37, 80, 68, 70, 45])) return 'application/pdf';
  throw const GatewayError(400, 'INVALID_DOCUMENT');
}

Future<Uint8List?> chooseProof(bool camera, {int maxBytes = limit}) async {
  if (camera) {
    final capture = await ImagePicker().pickImage(
      source: ImageSource.camera,
      requestFullMetadata: false,
      maxWidth: 2560,
      imageQuality: 90,
    );
    if (capture == null) return null;
    try {
      if (await capture.length() > limit) {
        throw const GatewayError(400, 'SIZE_LIMIT');
      }
      return await capture.readAsBytes();
    } finally {
      // ImagePicker creates a temporary camera capture, never the source library file.
      final temporary = File(capture.path);
      if (await temporary.exists()) await temporary.delete();
    }
  }
  final picked = await FilePicker.pickFile(
    type: FileType.custom,
    allowedExtensions: ['pdf', 'jpg', 'jpeg', 'png'],
  );
  if (picked == null) return null;
  final data = BytesBuilder(copy: false);
  await for (final part in picked.readAsByteStream()) {
    if (data.length + part.length > maxBytes) {
      throw const GatewayError(400, 'SIZE_LIMIT');
    }
    data.add(part);
  }
  return data.takeBytes();
}

Future<String> uploadMedia(
  Gateway g,
  Uint8List bytes,
  String key,
  String? kind,
  ValueChanged<String> progress, {
  String? uploaded,
  bool finished = false,
  Future<void> Function(String id, bool finished)? checkpoint,
}) async {
  final login = g.sessionGeneration;
  void requireLogin() {
    if (g.expired.value || g.sessionGeneration != login) {
      throw const GatewayError(401, 'SIGNED_OUT');
    }
  }

  requireLogin();
  final type = fileType(bytes);
  if (bytes.length > limit || kind == null && type == 'application/pdf') {
    throw const GatewayError(400, 'INVALID_DOCUMENT');
  }
  final ext = type == 'application/pdf'
      ? 'pdf'
      : type == 'image/png'
      ? 'png'
      : 'jpg';
  final String id;
  if (uploaded == null) {
    progress('Preparing file…');
    final ticket = await g.send(
      'mediaStart',
      key: key,
      body: {
        'filename': 'evidence.$ext',
        'size_bytes': bytes.length,
        'mime_type': type,
        'checksum_sha256': sha256.convert(bytes).toString(),
        'media_class': kind == null ? 'IMAGE' : 'VERIFICATION_DOCUMENT',
        if (kind != null) ...{
          'document_type': kind == 'INCORPORATION_CERTIFICATE'
              ? 'CAC_CERTIFICATE'
              : kind,
          'access_classification': 'DOMAIN_RESTRICTED',
        },
      },
    );
    final target = ticket['upload'] as Json;
    id = ticket['media']['media_id'] as String;
    requireLogin();
    await transferProof(g, target, bytes, progress);
    requireLogin();
    await checkpoint?.call(id, false);
  } else {
    id = uploaded;
  }
  final path = {'id': id};
  if (uploaded == null || !finished) {
    requireLogin();
    await g.send('mediaFinish', path: path, key: '${key}_finish', body: {});
    requireLogin();
    await checkpoint?.call(id, true);
  }
  progress('Checking security scan…');
  for (int i = 0; i < 30; i++) {
    requireLogin();
    final media = await g.send('mediaStatus', path: path);
    if (media['media_id'] != id) throw const GatewayError(502, 'INVALID_MEDIA');
    if (media['status'] == 'READY') {
      if (media['scan_status'] != 'CLEAN') {
        throw const GatewayError(422, 'SCAN_REJECTED');
      }
      return id;
    }
    if ([
      'QUARANTINED',
      'REJECTED',
      'FAILED',
      'DELETED',
    ].contains(media['status'])) {
      throw const GatewayError(422, 'SCAN_REJECTED');
    }
    await Future<void>.delayed(const Duration(seconds: 2));
  }
  throw const GatewayError(504, 'SCAN_PENDING');
}

class AttachProof extends StatefulWidget {
  const AttachProof(
    this.g, {
    this.record,
    this.task,
    this.incident,
    this.complete,
    super.key,
  }) : assert(
         (record != null ? 1 : 0) +
                 (task != null ? 1 : 0) +
                 (incident != null ? 1 : 0) ==
             1,
       );
  final Gateway g;
  final P264Result? record;
  final P076Result? task;
  final String? incident;
  final VoidCallback? complete;
  @override
  State<AttachProof> createState() => _AttachState();
}

class _AttachState extends State<AttachProof> {
  bool busy = false;
  String status = '';
  late String kind = widget.record?.verification_type == 'BUSINESS'
      ? 'INCORPORATION_CERTIFICATE'
      : 'ID_DOCUMENT_FRONT';
  void progress(String s) {
    if (mounted) setState(() => status = s);
  }

  Future<void> attach() async {
    if (busy) return;
    final camera = widget.task != null || widget.incident != null;
    final g = widget.g;
    final key = intent();
    Uint8List? bytes;
    setState(() {
      busy = true;
      status = '';
    });
    try {
      g.picking = true;
      try {
        bytes = await chooseProof(camera);
      } finally {
        g.picking = false;
      }
      if (!mounted || bytes == null) return;
      final captured = DateTime.now().toUtc().toIso8601String();
      fileType(bytes);
      final accepted = await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: Text(
            widget.incident != null
                ? 'Attach this incident photo?'
                : camera
                ? 'Attach this visit photo?'
                : 'Share evidence for verification?',
          ),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (camera) Image.memory(bytes!, height: 220),
                Text('Only submit evidence you are authorised to share.'),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Upload'),
            ),
          ],
        ),
      );
      if (accepted != true || !mounted) return;
      final id = await uploadMedia(
        g,
        bytes,
        key,
        camera ? null : kind,
        progress,
      );
      if (!mounted) return;
      if (widget.incident != null) {
        await g.sdk.p119(
          path: P119Path({'incident_id': widget.incident}),
          body: P119Body({
            'evidence_media': [id],
          }),
          key: '${key}_attach',
        );
      } else if (camera) {
        await g.sdk.p080(
          path: P080Path({'task_id': widget.task!.id}),
          key: '${key}_attach',
          body: P080Body({
            'media_id': id,
            'captured_at': captured,
            'kind': 'PHOTO',
          }),
        );
      } else {
        await g.sdk.p265(
          path: P265Path({'id': widget.record!.id}),
          key: '${key}_attach',
          body: P265Body({'media_id': id, 'evidence_type': kind}),
        );
      }
      progress('Evidence attached.');
      if (mounted) {
        widget.complete?.call();
      }
    } catch (e) {
      progress(
        e is GatewayError
            ? e.toString()
            : 'Cannot confirm upload. Check the record before trying again.',
      );
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Column(
    children: [
      if (widget.record != null)
        DropdownButtonFormField<String>(
          decoration: const InputDecoration(labelText: 'Evidence type'),
          initialValue: kind,
          items:
              (widget.record?.verification_type == 'BUSINESS'
                      ? ['INCORPORATION_CERTIFICATE']
                      : [
                          'ID_DOCUMENT_FRONT',
                          'ID_DOCUMENT_BACK',
                          'PHOTO_WITH_DOCUMENT',
                        ])
                  .map(
                    (k) => DropdownMenuItem(
                      value: k,
                      child: Text(k.toLowerCase().replaceAll('_', ' ')),
                    ),
                  )
                  .toList(),
          onChanged: busy ? null : (k) => setState(() => kind = k!),
        ),
      // A file selection or consent prompt is not a transfer.
      if (busy && status.isNotEmpty) const LinearProgressIndicator(),
      if (status.isNotEmpty) Semantics(liveRegion: true, child: Text(status)),
      OutlinedButton(
        onPressed: busy ? null : attach,
        child: Text(
          widget.incident != null
              ? 'Take incident photo'
              : widget.task != null
              ? 'Take visit photo'
              : 'Choose PDF or image',
        ),
      ),
    ],
  );
}

Future<void> transferProof(
  Gateway g,
  Json target,
  Uint8List bytes,
  ValueChanged<String> progress, {
  bool recovery = false,
}) async {
  final uri = Uri.parse(target['url']);
  const local = ['127.0.0.1', 'localhost', '10.0.2.2'];
  const allowed = String.fromEnvironment('PM_MEDIA_ORIGIN');
  final approved =
      uri.scheme == 'https' && uri.origin == allowed ||
      kDebugMode &&
          uri.scheme == 'http' &&
          local.contains(g.origin.host) &&
          local.contains(uri.host);
  if (!approved ||
      target['method'] != 'PUT' ||
      uri.userInfo.isNotEmpty ||
      uri.hasFragment ||
      (!recovery && g.expired.value)) {
    throw const GatewayError(502, 'INVALID_TICKET');
  }
  final put = http.Request('PUT', uri)..followRedirects = false;
  for (final e in ((target['headers'] ?? {}) as Map).entries) {
    final k = e.key.toString().toLowerCase();
    if (['host', 'content-length'].contains(k)) continue;
    if ([
      'authorization',
      'cookie',
      'proxy-authorization',
      'transfer-encoding',
    ].contains(k)) {
      throw const GatewayError(502, 'INVALID_HEADERS');
    }
    put.headers[k] = e.value as String;
  }
  put.bodyBytes = bytes;
  progress('Uploading securely…');
  final result = await g.client.send(put).timeout(const Duration(seconds: 90));
  await result.stream.drain<void>().timeout(const Duration(seconds: 30));
  if (result.statusCode < 200 || result.statusCode >= 300) {
    throw const GatewayError(502, 'UPLOAD_FAILED');
  }
}

Future<void> sendRecoveryFile(
  Gateway g,
  Uint8List bytes,
  String token,
  String kind,
  ValueChanged<String> progress,
) async {
  final type = fileType(bytes);
  if (bytes.length > limit ||
      kind == 'PHOTO_WITH_DOCUMENT' && type == 'application/pdf') {
    throw const GatewayError(422, 'INVALID_DOCUMENT');
  }
  final ticket = await g.sdk.p027(
    body: P027Body({
      'recovery_token': token,
      'evidence_type': kind,
      'filename': 'evidence.${type.split('/').last}',
      'mime_type': type,
      'size_bytes': bytes.length,
      'checksum_sha256': sha256.convert(bytes).toString(),
    }),
  );
  if (!DateTime.parse(ticket.upload.expires_at).isAfter(DateTime.now())) {
    throw const GatewayError(409, 'EXPIRED');
  }
  await transferProof(g, ticket.upload.data, bytes, progress, recovery: true);
  await g.sdk.p028(
    body: P028Body({'recovery_token': token, 'media_id': ticket.media_id}),
  );
}

Future<void> savePrivatePdf(Gateway g, Json ticket, String id, String name) =>
    _saveDocument(g, ticket, name, id);
Future<void> saveProfessionalAttachment(Gateway g, Json ticket) =>
    _saveDocument(g, ticket, 'ownesto-evidence', null);
const professionalLimit = 50 * 1024 * 1024;

String checkedExtension(Uint8List bytes, String? checksum) {
  final mime = fileType(bytes);
  if (checksum == null && mime != 'application/pdf' ||
      checksum != null &&
          sha256.convert(bytes).toString() != checksum.toLowerCase()) {
    throw const GatewayError(502, 'INVALID_DOCUMENT');
  }
  return mime == 'application/pdf'
      ? 'pdf'
      : mime == 'image/jpeg'
      ? 'jpg'
      : 'png';
}

Future<void> _saveDocument(
  Gateway g,
  Json ticket,
  String name,
  String? id,
) async {
  final uri = Uri.parse(ticket['url'] as String);
  const local = ['127.0.0.1', 'localhost', '10.0.2.2'];
  const allowed = String.fromEnvironment('PM_MEDIA_ORIGIN');
  final valid =
      uri.scheme == 'https' && uri.origin == allowed ||
      kDebugMode &&
          uri.scheme == 'http' &&
          local.contains(g.origin.host) &&
          local.contains(uri.host);
  if (!valid ||
      ticket['method'] != 'GET' ||
      (id != null && ticket['media_id'] != id) ||
      (id == null &&
          (ticket['sha256'] is! String ||
              !RegExp(r'^[a-fA-F0-9]{64}$').hasMatch(ticket['sha256']))) ||
      uri.userInfo.isNotEmpty ||
      uri.hasFragment ||
      g.expired.value ||
      !DateTime.parse(ticket['expires_at'] as String).isAfter(DateTime.now())) {
    throw const GatewayError(502, 'INVALID_TICKET');
  }
  final r = await g.client
      .send(http.Request('GET', uri)..followRedirects = false)
      .timeout(const Duration(seconds: 25));
  if (r.statusCode != 200) {
    throw const GatewayError(502, 'DOCUMENT_UNAVAILABLE');
  }
  final data = BytesBuilder(copy: false);
  await for (final part in r.stream.timeout(const Duration(seconds: 30))) {
    if (data.length + part.length > (id == null ? professionalLimit : limit)) {
      throw const GatewayError(422, 'SIZE_LIMIT');
    }
    data.add(part);
  }
  final bytes = data.takeBytes();
  try {
    if (g.expired.value) {
      throw const GatewayError(502, 'INVALID_DOCUMENT');
    }
    final ext = checkedExtension(bytes, id == null ? ticket["sha256"] : null);
    g.picking = true;
    await FilePicker.saveFile(
      fileName: '$name.$ext',
      bytes: bytes,
      mimeType: fileType(bytes),
    );
  } finally {
    g.picking = false;
    bytes.fillRange(0, bytes.length, 0);
  }
}

class ProfessionalUpload extends StatefulWidget {
  const ProfessionalUpload(
    this.g,
    this.engagement,
    this.path,
    this.done, {
    super.key,
  });
  final String? engagement;
  final Gateway g;
  final Json path;
  final VoidCallback done;
  @override
  State<ProfessionalUpload> createState() => _ProfessionalUploadState();
}

class _ProfessionalUploadState extends State<ProfessionalUpload> {
  String key = intent(), source = '', progress = '';
  String? id;
  bool uploaded = false, finished = false, busy = false;
  Uint8List? bytes;
  void tell(String text) {
    if (mounted) setState(() => progress = text);
  }

  @override
  void dispose() {
    bytes?.fillRange(0, bytes!.length, 0);
    super.dispose();
  }

  Future<void> pick() async {
    if (busy) return;
    final g = widget.g;
    g.picking = true;
    try {
      final b = await chooseProof(false, maxBytes: professionalLimit);
      if (b == null) return;
      if (!mounted || g.expired.value) {
        b.fillRange(0, b.length, 0);
        return;
      }
      final mime = fileType(b);
      bytes?.fillRange(0, bytes!.length, 0);
      bytes = b;
      key = intent();
      id = null;
      uploaded = finished = false;
      tell('$mime · ${b.length} bytes selected');
    } catch (_) {
      tell('Choose a PDF, JPEG or PNG up to 50 MB.');
    } finally {
      g.picking = false;
    }
  }

  Future<void> submit() async {
    final b = bytes, g = widget.g, sdk = g.sdk;
    final generation = g.sessionGeneration,
        target = widget.engagement,
        request = widget.path['id'];
    bool current() =>
        mounted &&
        !g.expired.value &&
        generation == g.sessionGeneration &&
        target != null &&
        target == widget.engagement &&
        request != null &&
        request == widget.path['id'] &&
        identical(b, bytes);
    if (busy || b == null || source.length < 3) {
      tell('Choose a file and explain its source.');
      return;
    }
    final accepted = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: const Text('Share this evidence?'),
        content: Text(
          'This file will be shared in the professional data room. Source · $source',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(c, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(c, true),
            child: const Text('Share'),
          ),
        ],
      ),
    );
    if (accepted != true || busy || !current()) return;
    final digest = sha256.convert(b).toString();
    setState(() => busy = true);
    final bound = {...widget.path}..remove('id');
    try {
      if (!uploaded) {
        final type = fileType(b);
        tell('Preparing secure transfer…');
        final ticket = await sdk.p198(
          path: P198Path(bound),
          key: key,
          body: P198Body({
            'filename': 'evidence.${type.split('/').last}',
            'mime_type': type,
            'size_bytes': b.length,
            'checksum_sha256': digest,
            'resumable': b.length > 8 * 1024 * 1024,
          }),
        );
        if (ticket.media_id == null || id != null && ticket.media_id != id) {
          throw const GatewayError(409, 'INVALID_TICKET');
        }
        if (!current()) return;
        id = ticket.media_id;
        if (ticket.parts == null) {
          await transferProof(g, ticket.data, b, tell);
        } else {
          int last = -1;
          while (current()) {
            final plan = await sdk.p201(
              path: P201Path({...bound, 'media_id': id}),
            );
            final received = plan.received ?? <int>[];
            final seen = received.toSet(), count = received.length;
            final size = plan.part_size_bytes, total = plan.part_count;
            if (size == null ||
                size < 1 ||
                total == null ||
                total != (b.length + size - 1) ~/ size ||
                count != seen.length ||
                seen.any((n) => n < 1 || n > total)) {
              throw const GatewayError(502, 'INVALID_PLAN');
            }
            if (count == plan.part_count) break;
            if (count <= last || plan.next?.isNotEmpty != true) {
              throw const GatewayError(502, 'INVALID_PLAN');
            }
            last = count;
            for (final part in plan.next!) {
              if (!current()) return;
              if (part.number == null || !seen.add(part.number!)) {
                throw const GatewayError(502, 'INVALID_PLAN');
              }
              final slice = professionalPart(
                b,
                size,
                part.number,
                part.size_bytes,
              );
              await transferProof(g, part.data, slice, tell);
              tell('Part ${part.number} of ${plan.part_count} sent.');
            }
          }
        }
        uploaded = true;
      }
      if (!current()) return;
      final path = {...bound, 'media_id': id};
      if (!finished) {
        final f = await sdk.p200(path: P200Path(path), key: '$key-finish');
        if (f.media_id != id) throw const GatewayError(409, 'INVALID_TICKET');
        finished = true;
      }
      tell('Checking security scan…');
      for (int attempt = 0; attempt < 30; attempt++) {
        if (!current()) return;
        final read = await sdk.p199(path: P199Path(path));
        if (read.media_id != id) {
          throw const GatewayError(409, 'INVALID_TICKET');
        }
        if (read.status == 'READY') {
          if (!current()) return;
          final receipt = await sdk.p197(
            path: P197Path(widget.path),
            key: '$key-link',
            body: P197Body({'media_id': id, 'provenance': source}),
          );
          if (!current()) return;
          if (!confirmedEvidence(
            receipt,
            request as String,
            target!,
            id!,
            digest,
            b.length,
          )) {
            throw const GatewayError(502, 'WRONG_DOCUMENT');
          }
          b.fillRange(0, b.length, 0);
          bytes = null;
          if (mounted) widget.done();
          return;
        }
        if ([
          'REJECTED',
          'QUARANTINED',
          'DELETED',
          'FAILED',
        ].contains(read.status)) {
          tell('This file was rejected. Choose another document.');
          return;
        }
        await Future<void>.delayed(const Duration(seconds: 2));
      }
      tell('Scan pending. Retry to check this upload.');
    } catch (_) {
      tell('Transfer unconfirmed. Retry the same file to check progress.');
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Column(
    children: [
      OutlinedButton(
        onPressed: busy ? null : pick,
        child: const Text('Choose evidence'),
      ),
      TextField(
        enabled: !busy,
        maxLength: 500,
        decoration: const InputDecoration(
          labelText: 'Where did this document come from?',
        ),
        onChanged: (v) => source = v.trim(),
      ),
      if (progress.isNotEmpty)
        Semantics(liveRegion: true, child: Text(progress)),
      if (bytes != null)
        FilledButton(
          onPressed: busy ? null : submit,
          child: Text(finished ? 'Check upload' : 'Upload evidence'),
        ),
    ],
  );
}

bool confirmedEvidence(
  P197Result receipt,
  String item,
  String engagement,
  String media,
  String digest,
  int size,
) =>
    receipt.id == item &&
    receipt.mandate_id == engagement &&
    receipt.media_id == media &&
    receipt.state == 'PROVIDED' &&
    receipt.sha256?.toLowerCase() == digest &&
    receipt.size_bytes == size;

Uint8List professionalPart(Uint8List data, int size, int? number, int? bytes) {
  if (size < 1 ||
      size > data.length ||
      number == null ||
      number < 1 ||
      number > 1 + (data.length - 1) ~/ size ||
      bytes == null ||
      bytes < 1 ||
      bytes > size) {
    throw const GatewayError(502, 'INVALID_PLAN');
  }
  final start = (number - 1) * size;
  if (start + bytes > data.length ||
      bytes < size && start + bytes != data.length) {
    throw const GatewayError(502, 'INVALID_PLAN');
  }
  return Uint8List.sublistView(data, start, start + bytes);
}
