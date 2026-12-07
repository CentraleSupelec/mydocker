package fr.centralesupelec.thuv.mappers;

import fr.centralesupelec.thuv.dtos.SaveStateDto;
import fr.centralesupelec.thuv.model.UserCourse;
import org.springframework.stereotype.Service;

import java.util.Date;

@Service
public class SaveStateMapper {
    public SaveStateDto convertToDto(UserCourse userCourse) {
        // savedAt stays null until the first save: a null date means "never saved"
        Date savedAt = userCourse.getSavedAt();
        return new SaveStateDto()
                .setSavedAt(
                        savedAt == null ? null : savedAt.toInstant().toEpochMilli()
                )
                .setLastSaveError(
                        userCourse.getLastSaveError()
                );
    }
}
