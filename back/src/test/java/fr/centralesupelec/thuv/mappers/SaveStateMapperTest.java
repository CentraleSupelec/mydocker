package fr.centralesupelec.thuv.mappers;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import fr.centralesupelec.thuv.dtos.SaveStateDto;
import fr.centralesupelec.thuv.model.UserCourse;
import org.junit.jupiter.api.Test;

import java.time.LocalDateTime;
import java.time.ZoneOffset;
import java.util.Date;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/**
 * users_courses.saved_at is nullable and stays null until the student saves for the first
 * time. The mapper must turn that into a null savedAt ("never saved"), not throw.
 */
class SaveStateMapperTest {

    private final SaveStateMapper mapper = new SaveStateMapper();

    @Test
    void neverSavedGivesNullSavedAt() {
        UserCourse userCourse = new UserCourse();
        userCourse.setSavedAt(null);

        SaveStateDto dto = mapper.convertToDto(userCourse);

        assertNull(dto.getSavedAt());
        assertNull(dto.getLastSaveError());
    }

    @Test
    void neverSavedKeepsTheLastSaveError() {
        UserCourse userCourse = new UserCourse();
        userCourse.setSavedAt(null);
        userCourse.setLastSaveError("disk full");

        SaveStateDto dto = mapper.convertToDto(userCourse);

        assertNull(dto.getSavedAt());
        assertEquals("disk full", dto.getLastSaveError());
    }

    @Test
    void savedGivesEpochMilliseconds() {
        long expected = LocalDateTime.of(2026, 3, 7, 12, 0).toInstant(ZoneOffset.UTC).toEpochMilli();
        UserCourse userCourse = new UserCourse();
        userCourse.setSavedAt(new Date(expected));

        SaveStateDto dto = mapper.convertToDto(userCourse);

        assertEquals(expected, dto.getSavedAt());
        assertNull(dto.getLastSaveError());
    }

    /**
     * The front tells "never saved" with savedAt === null; an absent field reads as undefined
     * and would show the "last submission" line with an empty date. The key must be present.
     */
    @Test
    void neverSavedSerialisesSavedAtAsAnExplicitNull() throws Exception {
        UserCourse userCourse = new UserCourse();
        userCourse.setSavedAt(null);

        SaveStateDto dto = mapper.convertToDto(userCourse);
        JsonNode json = new ObjectMapper().readTree(new ObjectMapper().writeValueAsString(dto));

        assertTrue(json.has("savedAt"));
        assertTrue(json.get("savedAt").isNull());
    }
}
