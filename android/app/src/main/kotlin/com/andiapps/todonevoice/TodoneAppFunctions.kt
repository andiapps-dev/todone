package com.andiapps.todonevoice

import androidx.annotation.RequiresApi
import androidx.appfunctions.AppFunctionAppUnknownException
import androidx.appfunctions.AppFunctionDeclaration
import androidx.appfunctions.AppFunctionInvalidArgumentException
import androidx.appfunctions.AppFunctionService
import androidx.appfunctions.AppFunctionServiceEntryPoint
import androidx.appfunctions.AppFunctionSerializable
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.time.LocalDate

/**
 * What an AI assistant (Gemini) can do in ToDone. The build generates the real
 * service, TodoneAppFunctionService, from this class (see the manifest).
 */
@RequiresApi(36)
@AppFunctionServiceEntryPoint(
    serviceName = "TodoneAppFunctionService",
    appFunctionXmlFileName = "todone_app_function_service",
)
abstract class BaseTodoneAppFunctionService : AppFunctionService() {

    /**
     * Adds a task to the user's ToDone todo app.
     *
     * @param title What to do, in the user's own words, for example "Buy milk".
     * @param listName The list to add it to, such as "Groceries". Leave empty for the default list.
     * @param dueDate The day it is due, if the user gave one.
     * @param notes Any extra detail the user wants kept with the task.
     * @return The task that was added and the list it went to.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    suspend fun addTask(
        title: String,
        listName: String? = null,
        dueDate: LocalDate? = null,
        notes: String? = null,
    ): AddedTask = withContext(Dispatchers.IO) {
        if (title.isBlank()) throw AppFunctionInvalidArgumentException("A task needs a title.")
        val saved = Prefs.load(applicationContext)
        val cfg = if (listName.isNullOrBlank()) saved else saved.copy(list = listName)
        val r = TodoneClient.addTask(cfg, title, dueDate?.toString(), notes)
        if (!r.ok) throw AppFunctionAppUnknownException(r.message)
        AddedTask(title = title.trim(), listName = r.listName, id = r.taskId)
    }
}

/** A task that was added to ToDone. */
@AppFunctionSerializable(isDescribedByKDoc = true)
data class AddedTask(
    /** The task's title. */
    val title: String,
    /** The list it was added to. */
    val listName: String,
    /** The task's id in ToDone. */
    val id: String,
)
