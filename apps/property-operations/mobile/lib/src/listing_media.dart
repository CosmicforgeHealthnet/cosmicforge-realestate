part of 'gateway.dart';

class PropertyPhoto {
  PropertyPhoto(Map<String, dynamic> raw)
    : id = _id(raw, 'id'),
      media = _id(raw, 'media_id'),
      purpose = _text(raw, 'purpose'),
      caption = _optional(raw, 'caption'),
      status = _text(raw, 'media_status');
  final String id, media, purpose, caption, status;
}

extension ListingMedia on Gateway {
  String _mediaPath(OwnerListing row) =>
      '/api/v1/owner/properties/${row.propertyId}/media';
  Future<List<PropertyPhoto>> propertyPhotos(
    Session account,
    OwnerListing listing,
  ) async {
    final data = await _request(
      _mediaPath(listing),
      method: 'GET',
      bearer: await _ownerBearer(account),
      paginated: true,
    );
    final items = data['data'];
    if (items is! List || _object(data['page'])['has_more'] != false) {
      throw Problem.contract;
    }
    return items
        .map((item) => PropertyPhoto(_object(item)))
        .where(
          (item) => {
            'PHOTO',
            'FLOOR_PLAN',
            'VIDEO',
            'VIRTUAL_TOUR',
          }.contains(item.purpose),
        )
        .toList();
  }

  Future<String> uploadPhoto(
    Session account,
    ProofFile file,
    String key,
    CancelToken cancel,
    ProgressCallback progress,
  ) async {
    if (!{'image/jpeg', 'image/png'}.contains(file.mime)) {
      throw Problem.invalid;
    }
    final result = await _request(
      '/api/v1/media/uploads',
      bearer: await _ownerBearer(account),
      key: key,
      body: {
        'filename': file.name,
        'size_bytes': file.bytes.length,
        'mime_type': file.mime,
        'checksum_sha256': file.digest,
        'media_class': 'IMAGE',
      },
    );
    final id = _id(_object(result['media']), 'media_id');
    await _transfer(_object(result['upload']), file, cancel, progress);
    return id;
  }

  Future<PropertyPhoto> linkPhoto(
    Session account,
    OwnerListing listing,
    Scan scan,
    String caption,
    String key,
  ) async {
    if (scan.status != 'READY' || scan.scan != 'CLEAN' || caption.isEmpty) {
      throw Problem.invalid;
    }
    final item = PropertyPhoto(
      await _request(
        _mediaPath(listing),
        key: key,
        bearer: await _ownerBearer(account),
        body: {'media_id': scan.id, 'purpose': 'PHOTO', 'caption': caption},
      ),
    );
    if (item.media != scan.id || item.purpose != 'PHOTO') {
      throw Problem.contract;
    }
    return item;
  }

  Future<bool> unlinkPhoto(
    Session account,
    OwnerListing listing,
    PropertyPhoto photo,
    String key,
  ) async {
    final result = await _request(
      '${_mediaPath(listing)}/${photo.id}',
      method: 'DELETE',
      key: key,
      bearer: await _ownerBearer(account),
      body: {},
    );
    if (result['removed'] != true || result['id'] != photo.id) {
      throw Problem.contract;
    }
    return true;
  }

  Future<OwnerListing> setPhotos(
    Session account,
    OwnerListing listing,
    List<String> media,
  ) async {
    if (listing.version == null ||
        media.length > 50 ||
        media.toSet().length != media.length ||
        !media.every(uuidV7.hasMatch)) {
      throw Problem.invalid;
    }
    final result = OwnerListing(
      await _request(
        '/api/v1/owner/listings/${listing.id}',
        version: listing.version,
        method: 'PATCH',
        bearer: await _ownerBearer(account),
        body: {
          'media': [
            for (final (position, id) in media.indexed)
              {'media_id': id, 'position': position, 'is_cover': position == 0},
          ],
        },
      ),
      detail: true,
    );
    if (result.id != listing.id ||
        result.propertyId != listing.propertyId ||
        result.version! <= listing.version!) {
      throw Problem.contract;
    }
    return result;
  }
}
