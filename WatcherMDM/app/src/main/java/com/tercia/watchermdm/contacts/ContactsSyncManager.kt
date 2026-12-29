package com.tercia.watchermdm.contacts

import android.content.ContentProviderOperation
import android.content.Context
import android.net.Uri
import android.provider.ContactsContract
import android.provider.ContactsContract.CommonDataKinds.Email
import android.provider.ContactsContract.CommonDataKinds.Organization
import android.provider.ContactsContract.CommonDataKinds.Phone
import android.provider.ContactsContract.CommonDataKinds.StructuredName
import android.provider.ContactsContract.Data
import android.provider.ContactsContract.RawContacts
import com.tercia.watchermdm.net.CorporateContactDto

data class ContactsSyncSummary(
    val synced: Int,
    val created: Int,
    val updated: Int,
    val deleted: Int
)

class ContactsSyncManager(private val context: Context) {

    fun sync(contacts: List<CorporateContactDto>): ContactsSyncSummary {
        val resolver = context.contentResolver
        val existingBySourceId = loadCorporateRawContacts()
        val incomingIds = HashSet<String>(contacts.size)

        var created = 0
        var updated = 0
        var deleted = 0

        for (contact in contacts) {
            incomingIds.add(contact.externalId)
            val existingId = existingBySourceId[contact.externalId]
            if (existingId == null) {
                insertContact(contact)
                created++
            } else {
                val current = loadContactFields(existingId, contact.externalId)
                if (current != contact) {
                    updateContact(existingId, contact)
                    updated++
                }
            }
        }

        for ((sourceId, rawContactId) in existingBySourceId) {
            if (sourceId !in incomingIds) {
                deleteContact(rawContactId)
                deleted++
            }
        }

        resolver.notifyChange(ContactsContract.Contacts.CONTENT_URI, null)
        return ContactsSyncSummary(
            synced = contacts.size,
            created = created,
            updated = updated,
            deleted = deleted
        )
    }

    private fun loadCorporateRawContacts(): Map<String, Long> {
        val out = LinkedHashMap<String, Long>()
        val projection = arrayOf(RawContacts._ID, RawContacts.SOURCE_ID)
        val selection = "${RawContacts.ACCOUNT_TYPE} = ? AND ${RawContacts.ACCOUNT_NAME} = ? AND ${RawContacts.DELETED} = 0"
        val args = arrayOf(ACCOUNT_TYPE, ACCOUNT_NAME)

        context.contentResolver.query(RawContacts.CONTENT_URI, projection, selection, args, null)?.use { cursor ->
            val idIdx = cursor.getColumnIndexOrThrow(RawContacts._ID)
            val srcIdx = cursor.getColumnIndexOrThrow(RawContacts.SOURCE_ID)
            while (cursor.moveToNext()) {
                val rawId = cursor.getLong(idIdx)
                val sourceId = cursor.getString(srcIdx)?.trim().orEmpty()
                if (sourceId.isNotEmpty()) {
                    out[sourceId] = rawId
                }
            }
        }
        return out
    }

    private fun loadContactFields(rawContactId: Long, externalId: String): CorporateContactDto {
        var fullName = ""
        var phone = ""
        var email = ""
        var department = ""
        var jobTitle = ""

        val projection = arrayOf(Data.MIMETYPE, Data.DATA1, Data.DATA4, Data.DATA5)
        val selection = "${Data.RAW_CONTACT_ID} = ?"
        val args = arrayOf(rawContactId.toString())

        context.contentResolver.query(Data.CONTENT_URI, projection, selection, args, null)?.use { cursor ->
            val mimeIdx = cursor.getColumnIndexOrThrow(Data.MIMETYPE)
            val d1Idx = cursor.getColumnIndexOrThrow(Data.DATA1)
            val d4Idx = cursor.getColumnIndexOrThrow(Data.DATA4)
            val d5Idx = cursor.getColumnIndexOrThrow(Data.DATA5)
            while (cursor.moveToNext()) {
                when (cursor.getString(mimeIdx)) {
                    StructuredName.CONTENT_ITEM_TYPE -> fullName = cursor.getString(d1Idx)?.trim().orEmpty()
                    Phone.CONTENT_ITEM_TYPE -> if (phone.isEmpty()) phone = cursor.getString(d1Idx)?.trim().orEmpty()
                    Email.CONTENT_ITEM_TYPE -> if (email.isEmpty()) email = cursor.getString(d1Idx)?.trim().orEmpty()
                    Organization.CONTENT_ITEM_TYPE -> {
                        jobTitle = cursor.getString(d4Idx)?.trim().orEmpty()
                        department = cursor.getString(d5Idx)?.trim().orEmpty()
                    }
                }
            }
        }

        return CorporateContactDto(
            externalId = externalId,
            fullName = fullName,
            phone = phone,
            email = email,
            department = department,
            jobTitle = jobTitle
        )
    }

    private fun insertContact(contact: CorporateContactDto) {
        val ops = ArrayList<ContentProviderOperation>()
        ops.add(
            ContentProviderOperation.newInsert(syncAdapterUri(RawContacts.CONTENT_URI))
                .withValue(RawContacts.ACCOUNT_TYPE, ACCOUNT_TYPE)
                .withValue(RawContacts.ACCOUNT_NAME, ACCOUNT_NAME)
                .withValue(RawContacts.SOURCE_ID, contact.externalId)
                .build()
        )
        appendDataInsertOps(ops, contact, rawContactId = null)
        context.contentResolver.applyBatch(ContactsContract.AUTHORITY, ops)
    }

    private fun updateContact(rawContactId: Long, contact: CorporateContactDto) {
        val ops = ArrayList<ContentProviderOperation>()
        ops.add(
            ContentProviderOperation.newDelete(syncAdapterUri(Data.CONTENT_URI))
                .withSelection("${Data.RAW_CONTACT_ID} = ?", arrayOf(rawContactId.toString()))
                .build()
        )
        appendDataInsertOps(ops, contact, rawContactId = rawContactId)
        context.contentResolver.applyBatch(ContactsContract.AUTHORITY, ops)
    }

    private fun deleteContact(rawContactId: Long) {
        context.contentResolver.delete(
            syncAdapterUri(RawContacts.CONTENT_URI),
            "${RawContacts._ID} = ? AND ${RawContacts.ACCOUNT_TYPE} = ? AND ${RawContacts.ACCOUNT_NAME} = ?",
            arrayOf(rawContactId.toString(), ACCOUNT_TYPE, ACCOUNT_NAME)
        )
    }

    private fun appendDataInsertOps(
        ops: MutableList<ContentProviderOperation>,
        contact: CorporateContactDto,
        rawContactId: Long?
    ) {
        fun newDataInsert(): ContentProviderOperation.Builder {
            val builder = ContentProviderOperation.newInsert(syncAdapterUri(Data.CONTENT_URI))
            return if (rawContactId == null) {
                builder.withValueBackReference(Data.RAW_CONTACT_ID, 0)
            } else {
                builder.withValue(Data.RAW_CONTACT_ID, rawContactId)
            }
        }

        ops.add(
            newDataInsert()
                .withValue(Data.MIMETYPE, StructuredName.CONTENT_ITEM_TYPE)
                .withValue(StructuredName.DISPLAY_NAME, contact.fullName)
                .build()
        )
        if (contact.phone.isNotEmpty()) {
            ops.add(
                newDataInsert()
                    .withValue(Data.MIMETYPE, Phone.CONTENT_ITEM_TYPE)
                    .withValue(Phone.NUMBER, contact.phone)
                    .withValue(Phone.TYPE, Phone.TYPE_WORK)
                    .build()
            )
        }
        if (contact.email.isNotEmpty()) {
            ops.add(
                newDataInsert()
                    .withValue(Data.MIMETYPE, Email.CONTENT_ITEM_TYPE)
                    .withValue(Email.ADDRESS, contact.email)
                    .withValue(Email.TYPE, Email.TYPE_WORK)
                    .build()
            )
        }
        if (contact.department.isNotEmpty() || contact.jobTitle.isNotEmpty()) {
            ops.add(
                newDataInsert()
                    .withValue(Data.MIMETYPE, Organization.CONTENT_ITEM_TYPE)
                    .withValue(Organization.TYPE, Organization.TYPE_WORK)
                    .withValue(Organization.TITLE, contact.jobTitle)
                    .withValue(Organization.DEPARTMENT, contact.department)
                    .build()
            )
        }
    }

    private fun syncAdapterUri(uri: Uri): Uri =
        uri.buildUpon()
            .appendQueryParameter(ContactsContract.CALLER_IS_SYNCADAPTER, "true")
            .appendQueryParameter(RawContacts.ACCOUNT_NAME, ACCOUNT_NAME)
            .appendQueryParameter(RawContacts.ACCOUNT_TYPE, ACCOUNT_TYPE)
            .build()

    companion object {
        const val ACCOUNT_TYPE = "com.tercia.watchermdm.contacts"
        const val ACCOUNT_NAME = "Directorio Corporativo"
    }
}
