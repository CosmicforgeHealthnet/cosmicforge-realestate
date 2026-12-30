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

Future<Uint8List?> chooseProof(bool camera) async {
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
    if (data.length + part.length > limit) {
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
  ValueChanged<String> progress,
) async {
  final type = fileType(bytes);
  if (bytes.length > limit || kind == null && type == 'application/pdf') {
    throw const GatewayError(400, 'INVALID_DOCUMENT');
  }
  final ext = type == 'application/pdf'
      ? 'pdf'
      : type == 'image/png'
      ? 'png'
      : 'jpg';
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
  final id = ticket['media']['media_id'] as String;
  await transferProof(g, target, bytes, progress);
  final path = {'id': id};
  await g.send('mediaFinish', path: path, key: '${key}_finish', body: {});
  progress('Checking security scan…');
  for (int i = 0; i < 30; i++) {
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
            camera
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
      if (busy) const LinearProgressIndicator(),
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

Future<void> savePrivatePdf(
  Gateway g,
  Json ticket,
  String id,
  String name,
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
      ticket['media_id'] != id ||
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
    if (data.length + part.length > limit) {
      throw const GatewayError(422, 'SIZE_LIMIT');
    }
    data.add(part);
  }
  final bytes = data.takeBytes();
  try {
    if (g.expired.value || fileType(bytes) != 'application/pdf') {
      throw const GatewayError(502, 'INVALID_DOCUMENT');
    }
    g.picking = true;
    await FilePicker.saveFile(
      fileName: '$name.pdf',
      bytes: bytes,
      mimeType: 'application/pdf',
    );
  } finally {
    g.picking = false;
    bytes.fillRange(0, bytes.length, 0);
  }
}
